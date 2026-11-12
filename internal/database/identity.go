package database

import "github.com/jackc/pgx/v5/pgxpool"

// IdentityPool shares the existing bounded pool with the account service.
func (s *Store) IdentityPool() *pgxpool.Pool { return s.pool }
