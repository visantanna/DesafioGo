package postgres

import (
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// NewDB cria o GORM sobre o pool do pgx, que continua controlando as conexões e os
// traces. Quem criou o pool continua responsável por fechá-lo.
func NewDB(pool *pgxpool.Pool) (*gorm.DB, error) {
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{
		Conn: stdlib.OpenDBFromPool(pool),
	}), &gorm.Config{
		// O log padrão escreve o SQL com os valores, o que exporia dados do cliente.
		Logger: logger.Discard,
		// Um comando isolado já é atômico no PostgreSQL.
		SkipDefaultTransaction: true,
		// A API sobe mesmo que o banco ainda não responda.
		DisableAutomaticPing: true,
	})
	if err != nil {
		return nil, fmt.Errorf("open gorm: %w", err)
	}
	return db, nil
}
