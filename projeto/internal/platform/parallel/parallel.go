// Package parallel executa tarefas em paralelo sem que uma delas derrube a aplicação.
package parallel

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"

	"golang.org/x/sync/errgroup"
)

// ErrPanic identifica o erro devolvido quando uma tarefa entra em panic.
var ErrPanic = errors.New("panic in parallel task")

// Task é uma tarefa que deve parar quando o contexto for cancelado.
type Task func(ctx context.Context) error

// Run executa as tarefas em paralelo e espera todas terminarem. O primeiro erro
// cancela o contexto das demais e é devolvido.
//
// Um panic em uma goroutine encerraria o processo inteiro, porque o Recoverer do
// chi só protege a goroutine da requisição. Aqui ele vira um erro comum.
func Run(ctx context.Context, tasks ...Task) error {
	group, ctx := errgroup.WithContext(ctx)
	for _, task := range tasks {
		group.Go(func() (err error) {
			defer func() {
				if cause := recover(); cause != nil {
					err = fmt.Errorf("%w: %v\n%s", ErrPanic, cause, debug.Stack())
				}
			}()
			return task(ctx)
		})
	}
	return group.Wait()
}
