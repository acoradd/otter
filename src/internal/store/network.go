package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
)

// Network are a workspace's network settings.
type Network struct {
	// ProxyURL is "" for the system's proxy (environment variables).
	ProxyURL       string
	TLSInsecure    bool
	CACertPath     string
	ClientCertPath string
	ClientKeyPath  string
	// CookieJar keeps the cookies servers set, in memory, until Otter closes.
	CookieJar bool
}

// WorkspaceNetwork returns the network settings of a workspace.
func (d *DB) WorkspaceNetwork(ctx context.Context, workspaceID int64) (Network, error) {
	var n Network
	err := d.db.QueryRowContext(ctx,
		`SELECT proxy_url, tls_insecure, ca_cert_path, client_cert_path, client_key_path, cookie_jar FROM workspace WHERE id = ?`,
		workspaceID).Scan(&n.ProxyURL, &n.TLSInsecure, &n.CACertPath, &n.ClientCertPath, &n.ClientKeyPath, &n.CookieJar)
	if errors.Is(err, sql.ErrNoRows) {
		return Network{}, apperr.New(apperr.NotFound)
	}
	return n, err
}

// SetWorkspaceNetwork stores the network settings of a workspace, paths
// and proxy trimmed. Checking them is the sender's job: a file may appear
// later.
func (d *DB) SetWorkspaceNetwork(ctx context.Context, workspaceID int64, n Network) error {
	t := strings.TrimSpace
	return mustAffect(d.db.ExecContext(ctx,
		`UPDATE workspace SET proxy_url = ?, tls_insecure = ?, ca_cert_path = ?, client_cert_path = ?, client_key_path = ?, cookie_jar = ?
		 WHERE id = ?`,
		t(n.ProxyURL), n.TLSInsecure, t(n.CACertPath), t(n.ClientCertPath), t(n.ClientKeyPath), n.CookieJar, workspaceID))
}
