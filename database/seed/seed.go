package seed

import "context"

// Seeder populates database tables with initial or demo data.
type Seeder interface {
	Run(ctx context.Context) error
}

// SeederFunc adapts a plain function into a Seeder.
type SeederFunc func(ctx context.Context) error

func (f SeederFunc) Run(ctx context.Context) error { return f(ctx) }

// Run executes one or more seeders sequentially.
func Run(ctx context.Context, seeders ...Seeder) error {
	for _, s := range seeders {
		if err := s.Run(ctx); err != nil {
			return err
		}
	}
	return nil
}
