package parallel

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestRunWaitsForAllTasks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // relógio simulado: o teste não espera de verdade
		start := time.Now()
		sleep := func(d time.Duration) Task {
			return func(context.Context) error { time.Sleep(d); return nil }
		}

		if err := Run(t.Context(), sleep(time.Second), sleep(3*time.Second)); err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed != 3*time.Second {
			t.Errorf("duração = %s, esperado 3s", elapsed)
		}
	})
}

func TestRunCancelsOtherTasksOnFailure(t *testing.T) {
	failure := errors.New("falha simulada")
	waitCancel := func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }

	if err := Run(t.Context(), waitCancel, func(context.Context) error { return failure }); !errors.Is(err, failure) {
		t.Errorf("erro = %v, esperado %v", err, failure)
	}
}

func TestRunTurnsPanicIntoError(t *testing.T) {
	err := Run(t.Context(), func(context.Context) error { panic("bug simulado") })

	if !errors.Is(err, ErrPanic) || !strings.Contains(err.Error(), "bug simulado") || !strings.Contains(err.Error(), "parallel_test.go") {
		t.Errorf("erro = %v, esperado o motivo do panic e onde ele ocorreu", err)
	}
}
