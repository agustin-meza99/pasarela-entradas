package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// PasarelaPago define el contrato de procesamiento de pagos (ISO 25010 - Mantenibilidad y Desacoplamiento).
type PasarelaPago interface {
	Cobrar(ctx context.Context, token string, monto float64, descripcion, email string) (map[string]any, error)
}

// GestorPasarela permite coexistencia de Culqi y el simulador de pruebas (ISO 25010 - Coexistencia y Adaptabilidad).
type GestorPasarela struct {
	culqi     *CulqiService
	simulador *PasarelaSimulada
	preferido string
}

func NuevoGestorPasarela(culqi *CulqiService, simulador *PasarelaSimulada, preferido string) *GestorPasarela {
	return &GestorPasarela{
		culqi:     culqi,
		simulador: simulador,
		preferido: preferido,
	}
}

func (g *GestorPasarela) Cobrar(ctx context.Context, token string, monto float64, descripcion, email string) (map[string]any, error) {
	if strings.HasPrefix(token, "tkn_") && g.culqi != nil {
		return g.culqi.Cobrar(ctx, token, monto, descripcion, email)
	}
	if strings.HasPrefix(token, "tok_") || g.preferido == "simulador" || g.culqi == nil {
		return g.simulador.Cobrar(ctx, token, monto, descripcion, email)
	}
	return g.culqi.Cobrar(ctx, token, monto, descripcion, email)
}

type TokenTarjeta struct {
	Vencimiento   string
	Titular       string
	Marca         string
	Ultimos4      string
	CreadoEn      time.Time
	TarjetaPrueba bool
}

type PasarelaSimulada struct {
	mu         sync.Mutex
	tokens     map[string]TokenTarjeta
	cargos     map[string]map[string]any
	latenciaMs int
}

func NuevaPasarela(latenciaMs int) *PasarelaSimulada {
	return &PasarelaSimulada{
		tokens:     make(map[string]TokenTarjeta),
		cargos:     make(map[string]map[string]any),
		latenciaMs: latenciaMs,
	}
}

func (p *PasarelaSimulada) LuhnValido(numero string) bool {
	var total int
	longitud := len(numero)
	for i := longitud - 1; i >= 0; i-- {
		d := int(numero[i] - '0')
		if (longitud-1-i)%2 == 1 {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		total += d
	}
	return total%10 == 0
}

func (p *PasarelaSimulada) DetectarMarca(numero string) string {
	if strings.HasPrefix(numero, "4") {
		return "Visa"
	}
	if len(numero) >= 2 {
		pref := numero[:2]
		if pref >= "51" && pref <= "55" {
			return "Mastercard"
		}
		if pref == "34" || pref == "37" {
			return "American Express"
		}
	}
	return "Otra"
}

func (p *PasarelaSimulada) EstaVencida(vencimiento string) bool {
	partes := strings.Split(vencimiento, "/")
	if len(partes) != 2 {
		return true
	}
	mes, err1 := strconv.Atoi(partes[0])
	anio, err2 := strconv.Atoi(partes[1])
	if err1 != nil || err2 != nil || mes < 1 || mes > 12 {
		return true
	}
	hoy := time.Now()
	anioCompleto := 2000 + anio
	if anioCompleto < hoy.Year() || (anioCompleto == hoy.Year() && time.Month(mes) < hoy.Month()) {
		return true
	}
	return false
}

func (p *PasarelaSimulada) Tokenizar(numero, vencimiento, titular string) (map[string]string, error) {
	var sb strings.Builder
	for _, c := range numero {
		if c >= '0' && c <= '9' {
			sb.WriteRune(c)
		}
	}
	numLimpio := sb.String()

	if len(numLimpio) < 13 || len(numLimpio) > 19 || !p.LuhnValido(numLimpio) {
		return nil, errors.New("número de tarjeta inválido")
	}
	if p.EstaVencida(vencimiento) {
		return nil, errors.New("la tarjeta está vencida o la fecha es incorrecta")
	}

	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return nil, errors.New("error interno generando token de pago")
	}
	token := "tok_" + hex.EncodeToString(b)
	ultimos4 := numLimpio[len(numLimpio)-4:]
	marca := p.DetectarMarca(numLimpio)

	p.mu.Lock()
	p.tokens[token] = TokenTarjeta{
		Vencimiento:   vencimiento,
		Titular:       titular,
		Marca:         marca,
		Ultimos4:      ultimos4,
		CreadoEn:      time.Now(),
		TarjetaPrueba: numLimpio == "4000000000000002",
	}
	p.mu.Unlock()

	return map[string]string{
		"token":            token,
		"marca":            marca,
		"tarjeta_ultimos4": ultimos4,
		"titular":          titular,
	}, nil
}

func (p *PasarelaSimulada) Cobrar(ctx context.Context, token string, monto float64, _, _ string) (map[string]any, error) {
	if p.latenciaMs > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(p.latenciaMs) * time.Millisecond):
		}
	}

	p.mu.Lock()
	info, existe := p.tokens[token]
	p.mu.Unlock()

	if !existe {
		return nil, errors.New("el token de pago no existe o ya expiró")
	}

	if info.TarjetaPrueba {
		return nil, errors.New("transacción rechazada por el banco emisor (fondos insuficientes o bloqueo)")
	}

	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return nil, errors.New("error interno generando identificador de cargo")
	}
	cargoID := "ch_" + hex.EncodeToString(b)

	res := map[string]any{
		"id":               cargoID,
		"estado":           "aprobado",
		"monto":            monto,
		"marca":            info.Marca,
		"tarjeta_ultimos4": info.Ultimos4,
		"titular":          info.Titular,
	}

	p.mu.Lock()
	p.cargos[cargoID] = res
	p.mu.Unlock()

	return res, nil
}

// --- Antibots: Limitador por IP (Ventana Deslizante) ---

// Limitador define el contrato de control de tasa por IP (memoria o Redis).
type Limitador interface {
	Permitir(ip string) (bool, int)
}

type LimitadorPeticiones struct {
	maximo         int
	ventana        time.Duration
	mu             sync.Mutex
	historial      map[string][]time.Time
	ultimaLimpieza time.Time
}

func NuevoLimitador(maximo, ventanaSeg int) *LimitadorPeticiones {
	return &LimitadorPeticiones{
		maximo:         maximo,
		ventana:        time.Duration(ventanaSeg) * time.Second,
		historial:      make(map[string][]time.Time),
		ultimaLimpieza: time.Now(),
	}
}

func (l *LimitadorPeticiones) Permitir(ip string) (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	ahora := time.Now()
	marcas := l.historial[ip]

	idx := 0
	for idx < len(marcas) && ahora.Sub(marcas[idx]) > l.ventana {
		idx++
	}
	marcas = marcas[idx:]

	if len(marcas) >= l.maximo {
		espera := l.ventana - ahora.Sub(marcas[0])
		l.historial[ip] = marcas
		sec := max(int(espera.Seconds()), 1)
		return false, sec
	}

	marcas = append(marcas, ahora)
	l.historial[ip] = marcas

	if ahora.Sub(l.ultimaLimpieza) > time.Minute {
		l.ultimaLimpieza = ahora
		for k, v := range l.historial {
			if len(v) == 0 || ahora.Sub(v[len(v)-1]) > l.ventana {
				delete(l.historial, k)
			}
		}
	}

	return true, 0
}

// --- Generador de QR Seguro y Verificación de Puerta ---

type ServicioEntradas struct {
	secreto string
}

func NuevoServicioEntradas(secreto string) *ServicioEntradas {
	return &ServicioEntradas{secreto: secreto}
}

func (e *ServicioEntradas) FirmarCodigo(codigo string) string {
	mac := hmac.New(sha256.New, []byte(e.secreto))
	mac.Write([]byte(codigo))
	return hex.EncodeToString(mac.Sum(nil))[:16]
}

func (e *ServicioEntradas) ContenidoQR(codigo string) string {
	return fmt.Sprintf("TIQUETERA|%s|%s", codigo, e.FirmarCodigo(codigo))
}

func (e *ServicioEntradas) ValidarContenidoQR(contenido string) (string, error) {
	partes := strings.Split(strings.TrimSpace(contenido), "|")
	if len(partes) != 3 || partes[0] != "TIQUETERA" {
		return "", errors.New("formato de QR desconocido")
	}
	codigo := partes[1]
	firma := partes[2]
	esperada := e.FirmarCodigo(codigo)

	if !hmac.Equal([]byte(firma), []byte(esperada)) {
		return "", errors.New("firma inválida o código adulterado")
	}
	return codigo, nil
}

func (e *ServicioEntradas) GenerarSVG(contenido string) (string, error) {
	png, err := qrcode.Encode(contenido, qrcode.Medium, 256)
	if err != nil {
		return "", err
	}
	encoded := base64.StdEncoding.EncodeToString(png)
	return fmt.Sprintf(`<img src="data:image/png;base64,%s" alt="QR" style="width:100%%;height:auto;" />`, encoded), nil
}

// --- Métricas Thread-Safe de Alta Frecuencia ---

type Metricas struct {
	mu         sync.RWMutex
	contadores map[string]int64
	inicio     time.Time
}

func NuevasMetricas() *Metricas {
	return &Metricas{
		contadores: make(map[string]int64),
		inicio:     time.Now(),
	}
}

func (m *Metricas) Sumar(nombre string, cant int64) {
	m.mu.Lock()
	m.contadores[nombre] += cant
	m.mu.Unlock()
}

func (m *Metricas) Resumen() map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()

	res := make(map[string]any)
	for k, v := range m.contadores {
		res[k] = v
	}
	res["segundos_activo"] = int(time.Since(m.inicio).Seconds())
	return res
}

func (m *Metricas) Reiniciar() {
	m.mu.Lock()
	m.contadores = make(map[string]int64)
	m.inicio = time.Now()
	m.mu.Unlock()
}

var EmailRegex = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
