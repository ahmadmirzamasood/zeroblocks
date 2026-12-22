package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ahmadmirzamasood/zeroblocks/internal/auth"
)

// ErrEncryptionKeyRequired indicates a backup whose secrets were encrypted with a key this server does not have.
var ErrEncryptionKeyRequired = errors.New("this backup contains secrets encrypted with another server's key; enter that server's encryption key, or choose to discard the secrets")

// secretRewriter moves restored secrets from the encryption key they were saved with to this server's key.
type secretRewriter struct {
	from    []*auth.SecretBox
	to      *auth.SecretBox
	rebind  func(string) string
	discard bool
}

func (w secretRewriter) decrypt(ciphertext string) (string, bool) {
	for _, box := range w.from {
		if plain, err := box.Decrypt(ciphertext); err == nil {
			return plain, true
		}
	}
	return "", false
}

// secretColumn describes one place secrets are stored. The statements are constants.
type secretColumn struct {
	list    string // selects row ID and stored value
	update  string // sets the stored value by row ID
	discard string // clears the secret, and whatever depends on it, by row ID
	isJSON  bool   // the value is a JSON string carrying encryptedValuePrefix
}

var secretColumns = []secretColumn{
	{
		list:    `SELECT id, totp_secret_enc FROM users WHERE totp_secret_enc <> ''`,
		update:  `UPDATE users SET totp_secret_enc = ? WHERE id = ?`,
		discard: `UPDATE users SET totp_secret_enc = '', totp_enabled = 0 WHERE id = ?`,
	},
	{
		list:    `SELECT id, secret_enc FROM webhooks WHERE secret_enc <> ''`,
		update:  `UPDATE webhooks SET secret_enc = ? WHERE id = ?`,
		discard: `UPDATE webhooks SET secret_enc = '', enabled = 0 WHERE id = ?`,
	},
	{
		list:    `SELECT key, value_json FROM settings`,
		update:  `UPDATE settings SET value_json = ? WHERE key = ?`,
		discard: `DELETE FROM settings WHERE key = ?`,
		isJSON:  true,
	},
}

func (w secretRewriter) run(ctx context.Context, tx *sql.Tx) error {
	for _, col := range secretColumns {
		stored, err := readSecrets(ctx, tx, col)
		if err != nil {
			return err
		}
		for id, ciphertext := range stored {
			plain, ok := w.decrypt(ciphertext)
			if !ok {
				if !w.discard {
					return ErrEncryptionKeyRequired
				}
				if _, err := tx.ExecContext(ctx, w.rebind(col.discard), id); err != nil {
					return fmt.Errorf("discarding unreadable secret: %w", err)
				}
				continue
			}
			value, err := w.to.Encrypt(plain)
			if err != nil {
				return fmt.Errorf("re-encrypting restored secret: %w", err)
			}
			if col.isJSON {
				raw, err := json.Marshal(encryptedValuePrefix + value)
				if err != nil {
					return fmt.Errorf("encoding restored secret: %w", err)
				}
				value = string(raw)
			}
			if _, err := tx.ExecContext(ctx, w.rebind(col.update), value, id); err != nil {
				return fmt.Errorf("saving restored secret: %w", err)
			}
		}
	}
	return nil
}

func readSecrets(ctx context.Context, tx *sql.Tx, col secretColumn) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, col.list)
	if err != nil {
		return nil, fmt.Errorf("listing restored secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]string)
	for rows.Next() {
		var id, value string
		if err := rows.Scan(&id, &value); err != nil {
			return nil, fmt.Errorf("scanning restored secret: %w", err)
		}
		if col.isJSON {
			ciphertext, ok := strings.CutPrefix(decodeStringJSON(value), encryptedValuePrefix)
			if !ok || !SecretSettingKeys[id] {
				continue
			}
			value = ciphertext
		}
		out[id] = value
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading restored secrets: %w", err)
	}
	return out, nil
}
