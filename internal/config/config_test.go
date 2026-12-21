package config

import "testing"

func TestCargarValoresPorDefecto(t *testing.T) {
	vars := []string{
		"DATABASE_URL", "MODO_RESERVA", "RESERVA_MINUTOS", "PASE_MINUTOS",
		"MAX_ENTRADAS_POR_CLIENTE", "SALA_ADMITIDOS_POR_SEG", "ANTIBOTS",
		"LIMITE_PETICIONES", "VENTANA_SEGUNDOS", "POOL_MAX", "POOL_TIMEOUT",
		"PAGO_LATENCIA_MS", "ADMIN_CLAVE", "SECRETO", "PUERTO",
		"CULQI_PUBLIC_KEY", "CULQI_SECRET_KEY", "PROVEEDOR_PAGO",
	}
	for _, k := range vars {
		t.Setenv(k, "")
	}

	cfg := Cargar()

	if cfg.ModoReserva != "sala" {
		t.Errorf("ModoReserva = %q, esperado %q", cfg.ModoReserva, "sala")
	}
	if cfg.ReservaMinutos != 5 || cfg.PaseMinutos != 15 || cfg.MaxEntradasCliente != 6 {
		t.Errorf("límites por defecto inesperados: res=%d pase=%d max=%d", cfg.ReservaMinutos, cfg.PaseMinutos, cfg.MaxEntradasCliente)
	}
	if !cfg.Antibots || cfg.LimitePeticiones != 60 || cfg.VentanaSegundos != 10 {
		t.Errorf("config antibots inesperada: activo=%v lim=%d ven=%d", cfg.Antibots, cfg.LimitePeticiones, cfg.VentanaSegundos)
	}
	if cfg.PoolMax != 50 || cfg.PoolTimeoutSec != 5.0 || cfg.Puerto != "8000" {
		t.Errorf("config pool/puerto inesperada: pool=%d timeout=%v puerto=%q", cfg.PoolMax, cfg.PoolTimeoutSec, cfg.Puerto)
	}
	if len(cfg.Secreto) != 64 {
		t.Errorf("secreto autogenerado debe tener 64 chars hex (32 bytes), obtenido %d", len(cfg.Secreto))
	}
}

func TestCargarVariablesPersonalizadasYModoInvalido(t *testing.T) {
	t.Setenv("MODO_RESERVA", "DIRECTO")
	t.Setenv("RESERVA_MINUTOS", "10")
	t.Setenv("ANTIBOTS", "0")
	t.Setenv("POOL_TIMEOUT", "12.5")
	t.Setenv("SECRETO", "secreto-fijo-prueba")
	t.Setenv("ADMIN_CLAVE", "clave-test")
	t.Setenv("PUERTO", "9090")
	t.Setenv("PROVEEDOR_PAGO", "simulador")

	cfg := Cargar()

	if cfg.ModoReserva != "directo" {
		t.Errorf("ModoReserva = %q, esperado directo", cfg.ModoReserva)
	}
	if cfg.ReservaMinutos != 10 || cfg.Antibots || cfg.PoolTimeoutSec != 12.5 {
		t.Errorf("overrides no aplicados: res=%d antibots=%v timeout=%v", cfg.ReservaMinutos, cfg.Antibots, cfg.PoolTimeoutSec)
	}
	if cfg.Secreto != "secreto-fijo-prueba" || cfg.AdminClave != "clave-test" || cfg.Puerto != "9090" {
		t.Errorf("credenciales/puerto inesperados: sec=%q adm=%q port=%q", cfg.Secreto, cfg.AdminClave, cfg.Puerto)
	}

	// Modo desconocido y números inválidos deben caer al valor por defecto
	t.Setenv("MODO_RESERVA", "desconocido")
	t.Setenv("POOL_MAX", "no-es-numero")
	t.Setenv("POOL_TIMEOUT", "abc")

	cfgFallback := Cargar()
	if cfgFallback.ModoReserva != "sala" {
		t.Errorf("modo inválido debería caer a sala, obtenido %q", cfgFallback.ModoReserva)
	}
	if cfgFallback.PoolMax != 50 || cfgFallback.PoolTimeoutSec != 5.0 {
		t.Errorf("fallbacks numéricos inválidos: pool=%d timeout=%v", cfgFallback.PoolMax, cfgFallback.PoolTimeoutSec)
	}
}
