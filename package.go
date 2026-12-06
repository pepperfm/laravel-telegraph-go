package telegraph

import (
	"context"
	"errors"

	"go.laravel.com"
	"go.laravel.com/db"
)

// Telegraph registers persistence with Laravel Go.
type Telegraph struct {
	queue *QueueOptions
}

var _ laravel.Package = (*Telegraph)(nil)

// New creates a package registration without connecting to Telegram or a database.
func New() *Telegraph { return &Telegraph{} }

// Register registers the package's service and migrations on the given registrar.
func (t *Telegraph) Register(app *laravel.Registrar) error {
	if t == nil || app == nil {
		return errors.New("telegraph: invalid package registration")
	}
	app.Services(t)
	app.Migrations(Migrations()...)
	if t.queue != nil {
		app.Jobs(QueuedRequest{})
	}
	return nil
}

// From returns the service registered on the Laravel application in ctx.
func From(ctx context.Context) *Telegraph { return laravel.ServicesOf[*Telegraph](ctx) }

// Store opens persistence on the current Laravel database after schema validation.
func (*Telegraph) Store(ctx context.Context) (*Store, error) {
	return NewStore(ctx, db.From(ctx))
}
