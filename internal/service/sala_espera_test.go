package service

import (
	"strings"
	"testing"
	"time"
)

func TestEmitirYValidarPase(t *testing.T) {
	sala := NuevaSalaEspera(50, 15, "secreto-sala-unitario")
	pase := sala.EmitirPase("ticket-abc123")

	if ticket := sala.ValidarPase(pase); ticket != "ticket-abc123" {
		t.Fatalf("ValidarPase devolvió %q, esperado %q", ticket, "ticket-abc123")
	}

	// Pase adulterado
	if ticket := sala.ValidarPase(pase + "0"); ticket != "" {
		t.Fatalf("pase adulterado debió rechazarse, devolvió %q", ticket)
	}

	// Formato inválido y timestamp no numérico
	if ticket := sala.ValidarPase("invalido"); ticket != "" {
		t.Fatalf("pase malformado debió rechazarse, devolvió %q", ticket)
	}
	if ticket := sala.ValidarPase("t1.no-numero.firma"); ticket != "" {
		t.Fatalf("pase con timestamp inválido debió rechazarse, devolvió %q", ticket)
	}

	// Pase firmado con otro secreto
	otraSala := NuevaSalaEspera(50, 15, "otro-secreto")
	if ticket := otraSala.ValidarPase(pase); ticket != "" {
		t.Fatalf("pase de otro secreto debió rechazarse, devolvió %q", ticket)
	}

	// Pase expirado
	salaExpirada := NuevaSalaEspera(50, -1, "secreto-sala-unitario")
	paseVencido := salaExpirada.EmitirPase("ticket-vencido")
	if ticket := sala.ValidarPase(paseVencido); ticket != "" {
		t.Fatalf("pase expirado debió rechazarse, devolvió %q", ticket)
	}
}

func TestEntrarConsultarYAdmitirSala(t *testing.T) {
	sala := NuevaSalaEspera(10, 15, "secreto-sala-fifo")

	t1, pos1 := sala.Entrar()
	t2, pos2 := sala.Entrar()
	if t1 == "" || t2 == "" || t1 == t2 {
		t.Fatalf("tickets inválidos o duplicados: t1=%q t2=%q", t1, t2)
	}
	if pos1 != 1 || pos2 != 2 {
		t.Fatalf("posiciones esperadas (1, 2), obtenidas (%d, %d)", pos1, pos2)
	}

	est := sala.Consultar(t1)
	if est == nil || est.Estado != "esperando" || est.Posicion == nil || *est.Posicion != 1 {
		t.Fatalf("estado inicial inesperado: %+v", est)
	}

	stop := make(chan struct{})
	go sala.IniciarAdmitidor(stop)
	time.Sleep(650 * time.Millisecond)
	close(stop)

	adm := sala.Consultar(t1)
	if adm == nil || adm.Estado != "admitido" || adm.Pase == nil || !strings.Contains(*adm.Pase, ".") {
		t.Fatalf("tras tick de admisión se esperaba estado admitido con pase, obtenido: %+v", adm)
	}
	if got := sala.ValidarPase(*adm.Pase); got != t1 {
		t.Fatalf("pase emitido no valida ticket original: got=%q want=%q", got, t1)
	}

	if sala.Consultar("no-existe") != nil {
		t.Fatal("ticket inexistente debe devolver nil")
	}

	res := sala.Resumen()
	if res.TotalLlegadas != 2 || res.Admitidos != 2 || res.EnCola != 0 {
		t.Fatalf("resumen inesperado: %+v", res)
	}
}

func TestLimpiarAbandonados(t *testing.T) {
	sala := NuevaSalaEspera(2, 15, "secreto-limpieza")
	sala.turnos["viejo"] = turnoInfo{numero: 1, llegada: time.Now().Unix() - 3600}
	sala.turnos["reciente"] = turnoInfo{numero: 2, llegada: time.Now().Unix()}

	sala.limpiarAbandonados()

	if _, existe := sala.turnos["viejo"]; existe {
		t.Error("el turno abandonado debió eliminarse")
	}
	if _, existe := sala.turnos["reciente"]; !existe {
		t.Error("el turno reciente debió conservarse")
	}
}
