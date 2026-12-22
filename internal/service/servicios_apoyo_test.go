package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLuhnValido(t *testing.T) {
	p := NuevaPasarela(0)
	casos := []struct {
		nombre string
		numero string
		espera bool
	}{
		{"Visa válida", "4242424242424242", true},
		{"Visa prueba rechazo Luhn válido", "4000000000000002", true},
		{"Mastercard válida", "5555555555554444", true},
		{"Número inválido", "4242424242424243", false},
	}

	for _, tc := range casos {
		t.Run(tc.nombre, func(t *testing.T) {
			if got := p.LuhnValido(tc.numero); got != tc.espera {
				t.Fatalf("LuhnValido(%q) = %v, esperado %v", tc.numero, got, tc.espera)
			}
		})
	}
}

func TestDetectarMarca(t *testing.T) {
	p := NuevaPasarela(0)
	casos := []struct {
		numero string
		marca  string
	}{
		{"4242424242424242", "Visa"},
		{"5100000000000000", "Mastercard"},
		{"340000000000000", "American Express"},
		{"6011000000000000", "Otra"},
	}

	for _, tc := range casos {
		if got := p.DetectarMarca(tc.numero); got != tc.marca {
			t.Errorf("DetectarMarca(%q) = %q, esperado %q", tc.numero, got, tc.marca)
		}
	}
}

func TestEstaVencida(t *testing.T) {
	p := NuevaPasarela(0)
	futuro := time.Now().AddDate(2, 0, 0).Format("01/06")
	pasado := time.Now().AddDate(-2, 0, 0).Format("01/06")

	if p.EstaVencida(futuro) {
		t.Errorf("EstaVencida(%q) debería ser false", futuro)
	}
	if !p.EstaVencida(pasado) {
		t.Errorf("EstaVencida(%q) debería ser true", pasado)
	}
	if !p.EstaVencida("13/30") || !p.EstaVencida("invalido") {
		t.Error("fechas malformadas deberían considerarse vencidas")
	}
}

func TestTokenizarYCobrarSimulador(t *testing.T) {
	p := NuevaPasarela(0)
	ctx := context.Background()
	futuro := time.Now().AddDate(2, 0, 0).Format("01/06")

	tok, err := p.Tokenizar("4242 4242 4242 4242", futuro, "Ana Perez")
	if err != nil {
		t.Fatalf("error inesperado al tokenizar: %v", err)
	}
	if !strings.HasPrefix(tok["token"], "tok_") {
		t.Fatalf("token debe iniciar con tok_, recibido: %q", tok["token"])
	}
	if tok["tarjeta_ultimos4"] != "4242" || tok["marca"] != "Visa" {
		t.Fatalf("metadatos de token inesperados: %+v", tok)
	}

	cargo, err := p.Cobrar(ctx, tok["token"], 270.00, "Entrada Paulo Londra", "ana@ejemplo.com")
	if err != nil {
		t.Fatalf("error inesperado al cobrar: %v", err)
	}
	if cargo["estado"] != "aprobado" || !strings.HasPrefix(cargo["id"].(string), "ch_") {
		t.Fatalf("respuesta de cobro inesperada: %+v", cargo)
	}

	// Tarjeta de prueba rechazada
	tokRechazo, err := p.Tokenizar("4000000000000002", futuro, "Juan Rechazo")
	if err != nil {
		t.Fatalf("error inesperado al tokenizar tarjeta de rechazo: %v", err)
	}
	if _, err := p.Cobrar(ctx, tokRechazo["token"], 125.00, "Prueba rechazo", "juan@ejemplo.com"); err == nil {
		t.Fatal("se esperaba rechazo bancario para la tarjeta 4000000000000002")
	}

	// Token inexistente y validaciones de tarjeta
	if _, err := p.Cobrar(ctx, "tok_inexistente", 100.00, "Prueba", "x@y.com"); err == nil {
		t.Fatal("se esperaba error para token inexistente")
	}
	if _, err := p.Tokenizar("4242424242424243", futuro, "Error"); err == nil {
		t.Fatal("se esperaba error por Luhn inválido")
	}
	if _, err := p.Tokenizar("4242424242424242", "01/20", "Vencida"); err == nil {
		t.Fatal("se esperaba error por tarjeta vencida")
	}

	// Cancelación de contexto durante latencia
	pLento := NuevaPasarela(500)
	ctxCancel, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pLento.Cobrar(ctxCancel, tok["token"], 100, "Test", "a@b.com"); err == nil {
		t.Fatal("se esperaba error por contexto cancelado")
	}
}

func TestCulqiServiceYGestorPasarela(t *testing.T) {
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/charges" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer llave-mock" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"charge","id":"chr_test_123","source":{"last_four":"4242","iin":{"card_brand":"Visa"}}}`))
	}))
	defer srvOK.Close()

	culqi := NuevoCulqiService("llave-mock")
	culqi.baseURL = srvOK.URL

	res, err := culqi.Cobrar(context.Background(), "tkn_test_abc", 185.00, "Occidente 1", "cliente@ejemplo.com")
	if err != nil {
		t.Fatalf("CulqiService.Cobrar falló: %v", err)
	}
	if res["id"] != "chr_test_123" || res["tarjeta_ultimos4"] != "4242" || res["marca"] != "Visa" {
		t.Fatalf("respuesta Culqi inesperada: %+v", res)
	}

	// GestorPasarela enruta tkn_ a Culqi y tok_ al simulador
	sim := NuevaPasarela(0)
	futuro := time.Now().AddDate(2, 0, 0).Format("01/06")
	tokSim, err := sim.Tokenizar("4242424242424242", futuro, "Ana")
	if err != nil {
		t.Fatalf("error tokenizando en simulador: %v", err)
	}
	gestor := NuevoGestorPasarela(culqi, sim, "culqi")

	resCulqi, err := gestor.Cobrar(context.Background(), "tkn_test_xyz", 0, "Importe mínimo", "a@b.com")
	if err != nil || resCulqi["id"] != "chr_test_123" {
		t.Fatalf("gestor debió enrutar tkn_ a Culqi: res=%+v err=%v", resCulqi, err)
	}
	resSim, err := gestor.Cobrar(context.Background(), tokSim["token"], 80, "Norte", "a@b.com")
	if err != nil || !strings.HasPrefix(resSim["id"].(string), "ch_") {
		t.Fatalf("gestor debió enrutar tok_ al simulador: res=%+v err=%v", resSim, err)
	}

	// Error rechazado por Culqi
	srvErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"object":"error","user_message":"Fondos insuficientes"}`))
	}))
	defer srvErr.Close()

	culqiErr := NuevoCulqiService("llave-mock")
	culqiErr.baseURL = srvErr.URL
	if _, err := culqiErr.Cobrar(context.Background(), "tkn_test_err", 100, "Test", "a@b.com"); err == nil || !strings.Contains(err.Error(), "Fondos insuficientes") {
		t.Fatalf("se esperaba error con user_message, obtenido: %v", err)
	}

	// Llave secreta vacía debe fallar rápido sin llamar a Culqi
	culqiSinLlave := NuevoCulqiService("")
	if _, err := culqiSinLlave.Cobrar(context.Background(), "tkn_test_empty", 100, "Test", "a@b.com"); err == nil {
		t.Fatal("se esperaba error cuando CULQI_SECRET_KEY está vacía")
	}
}

func TestLimitadorPeticiones(t *testing.T) {
	lim := NuevoLimitador(3, 10)

	for i := range 3 {
		ok, espera := lim.Permitir("192.168.1.10")
		if !ok || espera != 0 {
			t.Fatalf("petición %d debería permitirse, obtenido ok=%v espera=%d", i+1, ok, espera)
		}
	}

	ok, espera := lim.Permitir("192.168.1.10")
	if ok || espera < 1 {
		t.Fatalf("la 4ta petición debería bloquearse con espera >= 1, obtenido ok=%v espera=%d", ok, espera)
	}

	if okOtra, _ := lim.Permitir("192.168.1.20"); !okOtra {
		t.Fatal("una IP distinta debería ser permitida")
	}
}

func TestServicioEntradasQR(t *testing.T) {
	svc := NuevoServicioEntradas("secreto-prueba-unitario")
	codigo := "ORD-1A2B3C4D"
	contenido := svc.ContenidoQR(codigo)

	got, err := svc.ValidarContenidoQR(contenido)
	if err != nil || got != codigo {
		t.Fatalf("ValidarContenidoQR(%q) = (%q, %v), esperado (%q, nil)", contenido, got, err, codigo)
	}

	if _, err := svc.ValidarContenidoQR(contenido + "x"); err == nil {
		t.Fatal("QR con firma alterada debe rechazarse")
	}
	if _, err := svc.ValidarContenidoQR("OTRO|ORD-1|abc"); err == nil {
		t.Fatal("QR con formato desconocido debe rechazarse")
	}

	img, err := svc.GenerarSVG(contenido)
	if err != nil || !strings.Contains(img, "data:image/png;base64,") {
		t.Fatalf("GenerarSVG falló: err=%v len=%d", err, len(img))
	}
}

func TestMetricasConcurrenciaYEmailRegex(t *testing.T) {
	m := NuevasMetricas()
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.Sumar("reservas_ok", 1)
		}()
	}
	wg.Wait()

	if res := m.Resumen(); res["reservas_ok"] != int64(10) {
		t.Fatalf("reservas_ok = %v, esperado 10", res["reservas_ok"])
	}

	m.Reiniciar()
	if _, existe := m.Resumen()["reservas_ok"]; existe {
		t.Fatal("tras Reiniciar no debe persistir reservas_ok")
	}

	if !EmailRegex.MatchString("comprador@unamad.edu.pe") {
		t.Error("correo válido debería coincidir con EmailRegex")
	}
	if EmailRegex.MatchString("correo-invalido") {
		t.Error("correo sin dominio no debería coincidir con EmailRegex")
	}
}
