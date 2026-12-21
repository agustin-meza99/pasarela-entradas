package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pasarela-entradas/internal/config"
	"pasarela-entradas/internal/service"
)

func nuevoRouterDePrueba(t *testing.T, antibots bool, limite int, modo string) (*RouterHandler, *service.SalaEspera) {
	t.Helper()
	cfg := &config.Config{
		ModoReserva:         modo,
		ReservaMinutos:      5,
		PaseMinutos:         15,
		MaxEntradasCliente:  6,
		SalaAdmitidosPorSeg: 50,
		Antibots:            antibots,
		LimitePeticiones:    limite,
		VentanaSegundos:     10,
		AdminClave:          "clave-admin-test",
		Secreto:             "secreto-handler-test",
		CulqiPublicKey:      "pk_test_demo",
		ProveedorPago:       "simulador",
	}
	sala := service.NuevaSalaEspera(cfg.SalaAdmitidosPorSeg, cfg.PaseMinutos, cfg.Secreto)
	sim := service.NuevaPasarela(0)
	router := NuevoRouter(DependenciasRouter{
		Cfg:       cfg,
		Sala:      sala,
		Pasarela:  sim,
		Simulador: sim,
		LimiteIP:  service.NuevoLimitador(cfg.LimitePeticiones, cfg.VentanaSegundos),
		Entradas:  service.NuevoServicioEntradas(cfg.Secreto),
		Metricas:  service.NuevasMetricas(),
		StaticDir: t.TempDir(),
	})
	return router, sala
}

func TestEndpointsInformativosYSala(t *testing.T) {
	router, _ := nuevoRouterDePrueba(t, false, 60, "sala")

	// GET /api/config
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/config status = %d, esperado 200", rec.Code)
	}
	var cfgResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &cfgResp); err != nil {
		t.Fatalf("JSON inválido en /api/config: %v", err)
	}
	if cfgResp["modo"] != "sala" {
		t.Errorf("modo = %v, esperado sala", cfgResp["modo"])
	}

	// GET /api/salud
	recSalud := httptest.NewRecorder()
	router.ServeHTTP(recSalud, httptest.NewRequest(http.MethodGet, "/api/salud", nil))
	if recSalud.Code != http.StatusOK {
		t.Fatalf("GET /api/salud status = %d, esperado 200", recSalud.Code)
	}

	// POST /api/sala/entrar y GET /api/sala/{ticket}
	recEntrar := httptest.NewRecorder()
	router.ServeHTTP(recEntrar, httptest.NewRequest(http.MethodPost, "/api/sala/entrar", nil))
	if recEntrar.Code != http.StatusOK {
		t.Fatalf("POST /api/sala/entrar status = %d, esperado 200", recEntrar.Code)
	}
	var entrarResp struct {
		Ticket   string `json:"ticket"`
		Posicion int64  `json:"posicion"`
	}
	if err := json.Unmarshal(recEntrar.Body.Bytes(), &entrarResp); err != nil || entrarResp.Ticket == "" {
		t.Fatalf("respuesta /api/sala/entrar inválida: %s", recEntrar.Body.String())
	}

	recCons := httptest.NewRecorder()
	router.ServeHTTP(recCons, httptest.NewRequest(http.MethodGet, "/api/sala/"+entrarResp.Ticket, nil))
	if recCons.Code != http.StatusOK {
		t.Fatalf("GET /api/sala/{ticket} status = %d, esperado 200", recCons.Code)
	}

	// Ticket desconocido -> 404
	rec404 := httptest.NewRecorder()
	router.ServeHTTP(rec404, httptest.NewRequest(http.MethodGet, "/api/sala/no-existe", nil))
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("ticket desconocido status = %d, esperado 404", rec404.Code)
	}

	// POST /api/metricas/reiniciar sin clave -> 401; con clave -> 200
	recResetNoAuth := httptest.NewRecorder()
	router.ServeHTTP(recResetNoAuth, httptest.NewRequest(http.MethodPost, "/api/metricas/reiniciar", nil))
	if recResetNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("POST /api/metricas/reiniciar sin clave status = %d, esperado 401", recResetNoAuth.Code)
	}

	reqReset := httptest.NewRequest(http.MethodPost, "/api/metricas/reiniciar", nil)
	reqReset.Header.Set("X-Clave-Admin", "clave-admin-test")
	recReset := httptest.NewRecorder()
	router.ServeHTTP(recReset, reqReset)
	if recReset.Code != http.StatusOK {
		t.Fatalf("POST /api/metricas/reiniciar status = %d, esperado 200", recReset.Code)
	}

	// Cabeceras de seguridad presentes en respuestas API
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cabeceras de seguridad faltantes: %+v", rec.Header())
	}
}

func TestTokenizarEndpoint(t *testing.T) {
	router, _ := nuevoRouterDePrueba(t, false, 60, "sala")
	futuro := time.Now().AddDate(2, 0, 0).Format("01/06")

	// Tarjeta válida -> 200
	body := `{"numero":"4242424242424242","vencimiento":"` + futuro + `","cvv":"123","titular":"Ana"}`
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/simulador-pasarela/tokenizar", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("tokenizar válido status = %d, esperado 200 (%s)", rec.Code, rec.Body.String())
	}

	// JSON malformado -> 422
	recBad := httptest.NewRecorder()
	router.ServeHTTP(recBad, httptest.NewRequest(http.MethodPost, "/simulador-pasarela/tokenizar", strings.NewReader("{bad")))
	if recBad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("JSON malformado status = %d, esperado 422", recBad.Code)
	}

	// Tarjeta inválida -> 422
	recCard := httptest.NewRecorder()
	router.ServeHTTP(recCard, httptest.NewRequest(http.MethodPost, "/simulador-pasarela/tokenizar", strings.NewReader(`{"numero":"1234","vencimiento":"12/30","titular":"X"}`)))
	if recCard.Code != http.StatusUnprocessableEntity {
		t.Fatalf("tarjeta inválida status = %d, esperado 422", recCard.Code)
	}
}

func TestValidacionesSeguridadYAcceso(t *testing.T) {
	router, sala := nuevoRouterDePrueba(t, false, 60, "sala")
	paseValido := sala.EmitirPase("ticket-valido")

	// Reservar sin X-Pase -> 403
	recSinPase := httptest.NewRecorder()
	router.ServeHTTP(recSinPase, httptest.NewRequest(http.MethodPost, "/api/reservas", strings.NewReader(`{"asiento_id":1}`)))
	if recSinPase.Code != http.StatusForbidden {
		t.Fatalf("POST /api/reservas sin pase status = %d, esperado 403", recSinPase.Code)
	}

	// Reservar con X-Pase adulterado -> 403
	reqMalPase := httptest.NewRequest(http.MethodPost, "/api/reservas", strings.NewReader(`{"asiento_id":1}`))
	reqMalPase.Header.Set("X-Pase", paseValido+"x")
	recMalPase := httptest.NewRecorder()
	router.ServeHTTP(recMalPase, reqMalPase)
	if recMalPase.Code != http.StatusForbidden {
		t.Fatalf("POST /api/reservas con pase adulterado status = %d, esperado 403", recMalPase.Code)
	}

	// Cancelar reserva con ID inválido -> 400
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/reservas/abc", nil)
	reqDel.Header.Set("X-Pase", paseValido)
	recDel := httptest.NewRecorder()
	router.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusBadRequest {
		t.Fatalf("DELETE /api/reservas/abc status = %d, esperado 400", recDel.Code)
	}

	// Pagar con datos inválidos -> 422
	reqPago := httptest.NewRequest(http.MethodPost, "/api/pagos", strings.NewReader(`{"asiento_id":1,"comprador":"A","email":"malo","token_pago":"tok_1"}`))
	reqPago.Header.Set("X-Pase", paseValido)
	recPago := httptest.NewRecorder()
	router.ServeHTTP(recPago, reqPago)
	if recPago.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST /api/pagos datos inválidos status = %d, esperado 422", recPago.Code)
	}

	// Eventos/asientos con ID no numérico -> 400
	recEv := httptest.NewRecorder()
	router.ServeHTTP(recEv, httptest.NewRequest(http.MethodGet, "/api/eventos/xyz", nil))
	if recEv.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/eventos/xyz status = %d, esperado 400", recEv.Code)
	}
	recAs := httptest.NewRecorder()
	router.ServeHTTP(recAs, httptest.NewRequest(http.MethodGet, "/api/eventos/xyz/asientos", nil))
	if recAs.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/eventos/xyz/asientos status = %d, esperado 400", recAs.Code)
	}

	// Ver entrada sin email -> 400
	recEnt := httptest.NewRecorder()
	router.ServeHTTP(recEnt, httptest.NewRequest(http.MethodGet, "/api/entradas/ORD-1234", nil))
	if recEnt.Code != http.StatusBadRequest {
		t.Fatalf("GET /api/entradas sin email status = %d, esperado 400", recEnt.Code)
	}

	// Modo directo sin X-Sesion -> 400
	routerDirecto, _ := nuevoRouterDePrueba(t, false, 60, "directo")
	recSinSes := httptest.NewRecorder()
	routerDirecto.ServeHTTP(recSinSes, httptest.NewRequest(http.MethodPost, "/api/reservas", strings.NewReader(`{"asiento_id":1}`)))
	if recSinSes.Code != http.StatusBadRequest {
		t.Fatalf("modo directo sin X-Sesion status = %d, esperado 400", recSinSes.Code)
	}
}

func TestAdminAutenticacionYValidacionQR(t *testing.T) {
	router, _ := nuevoRouterDePrueba(t, false, 60, "sala")

	// Sin clave admin -> 401
	recNoAuth := httptest.NewRecorder()
	router.ServeHTTP(recNoAuth, httptest.NewRequest(http.MethodGet, "/api/admin/resumen", nil))
	if recNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/admin/resumen sin clave status = %d, esperado 401", recNoAuth.Code)
	}

	// Con clave admin válida y QR falsificado -> 200 estado "falsa"
	reqQR := httptest.NewRequest(http.MethodPost, "/api/admin/validar", strings.NewReader(`{"contenido":"TIQUETERA|ORD-FAKE|0000000000000000"}`))
	reqQR.Header.Set("X-Clave-Admin", "clave-admin-test")
	recQR := httptest.NewRecorder()
	router.ServeHTTP(recQR, reqQR)
	if recQR.Code != http.StatusOK {
		t.Fatalf("POST /api/admin/validar status = %d, esperado 200", recQR.Code)
	}
	if !strings.Contains(recQR.Body.String(), `"falsa"`) {
		t.Fatalf("se esperaba estado falsa para QR adulterado, obtenido: %s", recQR.Body.String())
	}
}

func TestMiddlewareAntibots429(t *testing.T) {
	router, _ := nuevoRouterDePrueba(t, true, 2, "sala")

	for i := range 2 {
		req := httptest.NewRequest(http.MethodGet, "/api/config", nil)
		req.RemoteAddr = "10.0.0.5:12345"
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("petición %d debió ser 200, obtenido %d", i+1, rec.Code)
		}
	}

	// 3ra petición desde misma IP -> 429 + Retry-After
	reqBloq := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	reqBloq.RemoteAddr = "10.0.0.5:12345"
	recBloq := httptest.NewRecorder()
	router.ServeHTTP(recBloq, reqBloq)
	if recBloq.Code != http.StatusTooManyRequests {
		t.Fatalf("3ra petición debió ser 429, obtenido %d", recBloq.Code)
	}
	if recBloq.Header().Get("Retry-After") == "" {
		t.Error("falta cabecera Retry-After en respuesta 429")
	}

	// X-Forwarded-For desde IP pública NO debe permitir bypass del rate limit
	reqPub := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	reqPub.RemoteAddr = "198.51.100.7:54321"
	reqPub.Header.Set("X-Forwarded-For", "203.0.113.99")
	if got := extraerIPCliente(reqPub); got != "198.51.100.7" {
		t.Fatalf("X-Forwarded-For desde IP pública no debe sobrescribir IP real, obtenido %q", got)
	}

	// X-Forwarded-For desde proxy local (loopback) SÍ se acepta si es IP válida
	reqProxy := httptest.NewRequest(http.MethodGet, "/api/config", nil)
	reqProxy.RemoteAddr = "127.0.0.1:54321"
	reqProxy.Header.Set("X-Forwarded-For", "203.0.113.99, 10.0.0.1")
	if got := extraerIPCliente(reqProxy); got != "203.0.113.99" {
		t.Fatalf("X-Forwarded-For desde proxy local debió devolver 203.0.113.99, obtenido %q", got)
	}
}
