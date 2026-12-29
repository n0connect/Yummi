package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/n0connect/yummi/orchestrator/internal/apperr"
)

// AssetType categorizes the discovered asset in the Attack Surface Matrix.
type AssetType string

const (
	AssetDomain      AssetType = "domain"
	AssetSubdomain   AssetType = "subdomain"
	AssetIP          AssetType = "ip"
	AssetPort        AssetType = "port"
	AssetService     AssetType = "service"
	AssetEndpoint    AssetType = "endpoint"
	AssetParameter   AssetType = "parameter"
	AssetCloudBucket AssetType = "cloud_bucket"
	AssetSecret      AssetType = "secret"
)

// AssetNode represents a node in the hierarchical attack surface tree.
type AssetNode struct {
	ID        string         `json:"id"`
	SessionID string         `json:"session_id"`
	ParentID  string         `json:"parent_id,omitempty"`
	Type      AssetType      `json:"type"`
	Value     string         `json:"value"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt int64          `json:"created_at"`
	UpdatedAt int64          `json:"updated_at"`
}

// AssetTree is a tree representation of an attack surface for visualization.
type AssetTree struct {
	AssetNode
	Children []*AssetTree `json:"children,omitempty"`
}

// AssetDelta summarizes new vs existing assets.
type AssetDelta struct {
	TotalAssets int         `json:"total_assets"`
	NewAssets   []AssetNode `json:"new_assets,omitempty"`
}

// SaveAsset upserts an asset record for a session, deduplicating by
// (session_id, parent_id, type, value) when ID is omitted so repeated scans
// refresh existing nodes instead of duplicating the ASM tree.
func (s *Store) SaveAsset(ctx context.Context, a AssetNode) (AssetNode, error) {
	now := time.Now().Unix()
	if a.ID == "" {
		var existingID string
		var existingCreated int64
		err := s.db.QueryRowContext(ctx, `
			SELECT id, created_at FROM assets
			WHERE session_id = ? AND COALESCE(parent_id, '') = ? AND type = ? AND LOWER(TRIM(value)) = LOWER(TRIM(?))
			LIMIT 1
		`, a.SessionID, a.ParentID, string(a.Type), a.Value).Scan(&existingID, &existingCreated)
		if err == nil && existingID != "" {
			a.ID = existingID
			a.CreatedAt = existingCreated
		} else {
			a.ID = uuid.New().String()
			a.CreatedAt = now
		}
	}
	a.UpdatedAt = now
	if a.Metadata == nil {
		a.Metadata = make(map[string]any)
	}

	metaBytes, err := json.Marshal(a.Metadata)
	if err != nil {
		return AssetNode{}, apperr.Wrap(apperr.EncodeFailed, err, "marshal asset metadata")
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO assets (id, session_id, parent_id, type, value, metadata, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			parent_id=excluded.parent_id,
			type=excluded.type,
			value=excluded.value,
			metadata=excluded.metadata,
			updated_at=excluded.updated_at
	`, a.ID, a.SessionID, a.ParentID, string(a.Type), a.Value, string(metaBytes), a.CreatedAt, a.UpdatedAt)
	if err != nil {
		return AssetNode{}, apperr.Wrap(apperr.StoreWrite, err, "insert/update asset")
	}

	return a, nil
}

// ListAssets returns all assets for a given session.
func (s *Store) ListAssets(ctx context.Context, sessionID string) ([]AssetNode, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, session_id, parent_id, type, value, metadata, created_at, updated_at
		FROM assets
		WHERE session_id = ?
		ORDER BY created_at ASC
	`, sessionID)
	if err != nil {
		return nil, apperr.Wrap(apperr.StoreRead, err, "query assets")
	}
	defer func() { _ = rows.Close() }()

	var out []AssetNode
	for rows.Next() {
		var a AssetNode
		var parentID, metaStr sql.NullString
		var typ string
		if err := rows.Scan(&a.ID, &a.SessionID, &parentID, &typ, &a.Value, &metaStr, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, apperr.Wrap(apperr.StoreRead, err, "scan asset")
		}
		a.Type = AssetType(typ)
		if parentID.Valid {
			a.ParentID = parentID.String
		}
		decodeColumn(metaStr.String, &a.Metadata, "metadata of asset "+a.ID)
		if a.Metadata == nil {
			a.Metadata = make(map[string]any)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, apperr.Wrap(apperr.StoreRead, err, "list assets")
	}
	return out, nil
}

// GetAssetTree builds a hierarchical tree of assets for a session.
func (s *Store) GetAssetTree(ctx context.Context, sessionID string) ([]*AssetTree, error) {
	nodes, err := s.ListAssets(ctx, sessionID)
	if err != nil {
		return nil, err
	}

	nodeMap := make(map[string]*AssetTree, len(nodes))
	for _, n := range nodes {
		nodeMap[n.ID] = &AssetTree{
			AssetNode: n,
			Children:  make([]*AssetTree, 0),
		}
	}

	var roots []*AssetTree
	for _, n := range nodes {
		treeNode := nodeMap[n.ID]
		if n.ParentID != "" && nodeMap[n.ParentID] != nil {
			parent := nodeMap[n.ParentID]
			parent.Children = append(parent.Children, treeNode)
		} else {
			roots = append(roots, treeNode)
		}
	}

	return roots, nil
}
