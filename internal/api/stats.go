package api

import (
	"context"
	"net/http"

	"assetkit/internal/model"
)

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var assets, assetTypes, customFields, tags, users, attachments, views int
	count := func(query string, dst *int) {
		_ = s.DB.QueryRowContext(ctx, query).Scan(dst)
	}
	count(`SELECT COUNT(*) FROM assets`, &assets)
	count(`SELECT COUNT(*) FROM asset_types`, &assetTypes)
	count(`SELECT COUNT(*) FROM custom_fields`, &customFields)
	count(`SELECT COUNT(*) FROM tags`, &tags)
	count(`SELECT COUNT(*) FROM users`, &users)
	count(`SELECT COUNT(*) FROM attachments`, &attachments)
	count(`SELECT COUNT(*) FROM saved_views`, &views)

	type typeCount struct {
		Key   string `json:"key"`
		Name  string `json:"name"`
		Count int    `json:"count"`
	}
	byType := []typeCount{}
	rows, err := s.DB.QueryContext(ctx, `SELECT t.key, t.name, COUNT(a.id) FROM asset_types t
		LEFT JOIN assets a ON a.asset_type_id = t.id GROUP BY t.id ORDER BY t.position, t.name`)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	for rows.Next() {
		var tc typeCount
		if err := rows.Scan(&tc.Key, &tc.Name, &tc.Count); err != nil {
			rows.Close()
			s.writeError(w, r, err)
			return
		}
		byType = append(byType, tc)
	}
	rows.Close()

	recent := func(order string) []map[string]any {
		out := []map[string]any{}
		qrows, err := s.DB.QueryContext(ctx, `SELECT a.id, a.name, t.name, a.status, a.updated_at
			FROM assets a JOIN asset_types t ON t.id = a.asset_type_id ORDER BY `+order+` LIMIT 5`)
		if err != nil {
			return out
		}
		defer qrows.Close()
		for qrows.Next() {
			var id, name, typeName, status, updated string
			if err := qrows.Scan(&id, &name, &typeName, &status, &updated); err == nil {
				out = append(out, map[string]any{"id": id, "name": name, "asset_type": typeName,
					"status": status, "updated_at": updated})
			}
		}
		return out
	}
	p := principalFrom(ctx)
	savedViews := []model.SavedView{}
	vrows, err := s.DB.QueryContext(ctx, `SELECT id, user_id, name, config, created_at, updated_at
		FROM saved_views WHERE user_id = ? ORDER BY updated_at DESC LIMIT 5`, p.UserID)
	if err == nil {
		for vrows.Next() {
			var v model.SavedView
			var config string
			if err := vrows.Scan(&v.ID, &v.UserID, &v.Name, &config, &v.CreatedAt, &v.UpdatedAt); err == nil {
				v.Config = map[string]any{}
				savedViews = append(savedViews, v)
			}
		}
		vrows.Close()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"counts": map[string]int{
			"assets": assets, "asset_types": assetTypes, "custom_fields": customFields,
			"tags": tags, "users": users, "attachments": attachments, "saved_views": views,
		},
		"assets_by_type":       byType,
		"recently_updated":     recent("a.updated_at DESC"),
		"recently_created":     recent("a.created_at DESC"),
		"saved_views":          savedViews,
		"recently_inventoried": recentInventoried(ctx, s.DB),
	})
}

type inventoryRow struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Source    string `json:"source"`
	Timestamp string `json:"last_inventory_at"`
}

func recentInventoried(ctx context.Context, q querier) []inventoryRow {
	out := []inventoryRow{}
	rows, err := q.QueryContext(ctx, `SELECT id, name, COALESCE(inventory_source, ''), last_inventory_at
		FROM assets WHERE last_inventory_at IS NOT NULL ORDER BY last_inventory_at DESC LIMIT 5`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var r inventoryRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Source, &r.Timestamp); err == nil {
			out = append(out, r)
		}
	}
	return out
}
