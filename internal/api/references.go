package api

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func referencingWorkflows(ctx context.Context, tx pgx.Tx, field, id string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT name FROM workflows
		WHERE jsonb_typeof(nodes_json) = 'array'
		AND EXISTS (
			SELECT 1 FROM jsonb_array_elements(nodes_json) AS n(node)
			WHERE n.node->>($1::text) = $2
		)
		ORDER BY name`, field, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return names, nil
}
