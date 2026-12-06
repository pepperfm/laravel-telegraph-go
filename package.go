package telegraph

import (
	"context"
	"fmt"

	"go.laravel.com"
	"go.laravel.com/db"
)

// Telegraph registers persistence and explicitly enabled jobs with Laravel Go.
type Telegraph struct {
	queue *QueueOptions
}

var _ laravel.Package = (*Telegraph)(nil)

// New creates a package registration without connecting to Telegram or a database.
func New() *Telegraph { return &Telegraph{} }

// Register registers the package's service and migrations on the given registrar.
func (t *Telegraph) Register(app *laravel.Registrar) error {
	if t == nil || app == nil || (t.queue != nil && t.queue.Transport != nil && nilIO(t.queue.Transport)) {
		return fmt.Errorf("telegraph: invalid package registration: %w", ErrInvalidInput)
	}
	app.Services(t)
	app.Migrations(Migrations()...)
	if t.queue != nil {
		app.Jobs(QueuedRequest{})
	}
	return nil
}

// From returns the service registered on the Laravel application in ctx.
// Like laravel.ServicesOf, it requires an application scope and installed package.
func From(ctx context.Context) *Telegraph { return laravel.ServicesOf[*Telegraph](ctx) }

// Store opens persistence on the current Laravel database after schema validation.
func (t *Telegraph) Store(ctx context.Context) (*Store, error) {
	if t == nil || ctx == nil {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return NewStore(ctx, db.From(ctx))
}
