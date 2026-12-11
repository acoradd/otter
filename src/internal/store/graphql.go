package store

import (
	"context"
	"database/sql"
	"errors"
)

// GraphQLSchema is the schema of a GraphQL request, as last fetched by
// introspection: the JSON the server answered. A local cache: never
// exported nor synced.
type GraphQLSchema struct {
	FetchedAt int64 // Unix ms; 0 when none was fetched
	Schema    string
}

// GraphQLSchemaOf returns the cached schema of a request (empty if none).
func (d *DB) GraphQLSchemaOf(ctx context.Context, requestID int64) (GraphQLSchema, error) {
	var s GraphQLSchema
	err := d.db.QueryRowContext(ctx, `SELECT fetched_at, schema FROM graphql_schema WHERE request_id = ?`, requestID).
		Scan(&s.FetchedAt, &s.Schema)
	if errors.Is(err, sql.ErrNoRows) {
		return GraphQLSchema{}, nil
	}
	return s, err
}

// SetGraphQLSchema caches the schema of a request.
func (d *DB) SetGraphQLSchema(ctx context.Context, requestID int64, s GraphQLSchema) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if err := exists(ctx, tx, `SELECT 1 FROM request WHERE id = ?`, requestID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx,
			`INSERT INTO graphql_schema (request_id, fetched_at, schema) VALUES (?, ?, ?)
			 ON CONFLICT (request_id) DO UPDATE SET fetched_at = excluded.fetched_at, schema = excluded.schema`,
			requestID, s.FetchedAt, s.Schema)
		return err
	})
}
