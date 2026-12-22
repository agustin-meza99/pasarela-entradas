package service

import (
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func nuevoClienteMiniRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return mr, rdb
}

func TestSalaEsperaRedisFlujoCompleto(t *testing.T) {
	_, rdb := nuevoClienteMiniRedis(t)
	sala := NuevaSalaEsperaRedis(rdb, 10, 15, "secreto-redis-unitario")

	// Ingreso FIFO distribuido
	t1, pos1 := sala.Entrar()
	t2, pos2 := sala.Entrar()
	if t1 == "" || t2 == "" || t1 == t2 {
		t.Fatalf("tickets inválidos o duplicados: t1=%q t2=%q", t1, t2)
	}
	if pos1 != 1 || pos2 != 2 {
		t.Fatalf("posiciones esperadas (1, 2), obtenidas (%d, %d)", pos1, pos2)
	}

	// Estado inicial esperando
	est := sala.Consultar(t1)
	if est == nil || est.Estado != "esperando" || est.Posicion == nil || *est.Posicion != 1 {
		t.Fatalf("estado inicial inesperado: %+v", est)
	}

	// Ticket inexistente -> nil
	if sala.Consultar("inexistente") != nil {
		t.Fatal("ticket inexistente debe devolver nil")
	}

	// Arrancar admitidor con script Lua
	stop := make(chan struct{})
	go sala.IniciarAdmitidor(stop)
	time.Sleep(650 * time.Millisecond)
	close(stop)

	adm := sala.Consultar(t1)
	if adm == nil || adm.Estado != "admitido" || adm.Pase == nil || !strings.Contains(*adm.Pase, ".") {
		t.Fatalf("se esperaba admitido con pase HMAC, obtenido: %+v", adm)
	}

	// Validar pase emitido y casos inválidos
	if got := sala.ValidarPase(*adm.Pase); got != t1 {
		t.Fatalf("ValidarPase devolvió %q, esperado %q", got, t1)
	}
	if sala.ValidarPase(*adm.Pase+"x") != "" || sala.ValidarPase("malformado") != "" || sala.ValidarPase("t.abc.firma") != "" {
		t.Fatal("pases inválidos debieron rechazarse")
	}

	// Resumen de la sala
	res := sala.Resumen()
	if res.TotalLlegadas != 2 || res.Admitidos != 2 || res.EnCola != 0 || res.AdmitidosPorSeg != 10 {
		t.Fatalf("resumen inesperado: %+v", res)
	}
}

func TestLimitadorRedisVentanaDeslizante(t *testing.T) {
	_, rdb := nuevoClienteMiniRedis(t)
	lim := NuevoLimitadorRedis(rdb, 3, 2) // 3 req cada 2s

	for i := range 3 {
		ok, espera := lim.Permitir("203.0.113.10")
		if !ok || espera != 0 {
			t.Fatalf("petición %d debió permitirse, obtenido ok=%v espera=%d", i+1, ok, espera)
		}
	}

	// 4ta petición bloqueada
	ok, espera := lim.Permitir("203.0.113.10")
	if ok || espera < 1 {
		t.Fatalf("4ta petición debió bloquearse con espera >= 1, obtenido ok=%v espera=%d", ok, espera)
	}

	// Otra IP no se ve afectada
	if okOtra, _ := lim.Permitir("203.0.113.20"); !okOtra {
		t.Fatal("IP distinta debió permitirse")
	}
}
