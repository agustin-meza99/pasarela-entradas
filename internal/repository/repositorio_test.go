package repository

import (
	"errors"
	"testing"
	"time"

	"pasarela-entradas/internal/domain"
)

func TestValidarReservaActiva(t *testing.T) {
	cliente := "ticket-1"
	otro := "ticket-2"
	futuro := time.Now().Add(5 * time.Minute)
	pasado := time.Now().Add(-1 * time.Minute)

	if err := validarReservaActiva("reservado", &cliente, &futuro, cliente); err != nil {
		t.Fatalf("reserva activa válida devolvió error: %v", err)
	}

	if err := validarReservaActiva("vendido", &cliente, &futuro, cliente); err == nil {
		t.Fatal("asiento vendido debe devolver error")
	}

	if err := validarReservaActiva("reservado", &otro, &futuro, cliente); !errors.Is(err, domain.ErrConflictoReserva) {
		t.Fatalf("reserva de otro cliente debe devolver ErrConflictoReserva, obtenido: %v", err)
	}

	if err := validarReservaActiva("reservado", &cliente, &pasado, cliente); !errors.Is(err, domain.ErrConflictoReserva) {
		t.Fatalf("reserva expirada debe devolver ErrConflictoReserva, obtenido: %v", err)
	}

	if err := validarReservaActiva("libre", nil, nil, cliente); !errors.Is(err, domain.ErrConflictoReserva) {
		t.Fatalf("asiento libre debe devolver ErrConflictoReserva, obtenido: %v", err)
	}
}
