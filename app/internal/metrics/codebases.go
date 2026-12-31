package metrics

import (
	"context"
	"sort"
	"time"
)

const codebaseInventoryExpr = "max by (codebase_path, collection_name) (icontext_collection_rows)"

func (client *Client) CodebaseInventory(ctx context.Context) ([]Codebase, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	at := client.now().UTC().Truncate(time.Second)
	samples, err := client.Query(ctx, codebaseInventoryExpr, at)
	if err != nil {
		return nil, err
	}
	return codebasesFromSamples(samples), nil
}

func codebasesFromSamples(samples []Sample) []Codebase {
	rows := make([]Codebase, 0, len(samples))
	for _, sample := range samples {
		if len(sample.Values) > 0 {
			rows = append(rows, Codebase{
				Path:       sample.Metric["codebase_path"],
				Collection: sample.Metric["collection_name"],
				Chunks:     sample.Values[0][1],
			})
		}
	}
	sort.Slice(rows, func(left, right int) bool {
		a, b := rows[left], rows[right]
		if a.Path == b.Path {
			return a.Collection < b.Collection
		}
		return a.Path < b.Path
	})
	return rows
}
