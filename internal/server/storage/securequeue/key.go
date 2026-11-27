package securequeue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"laz/internal/common/persistence/sqlutil"
	"laz/internal/common/queue"
	"laz/internal/server/common/encryption"
	"strings"
)

func VerifyEncryptionKey(ctx context.Context, s *queue.SQLStore, box *encryption.Cipher) error {
	rebind, bindErr := sqlutil.NewRebinder(s.Dialect())
	if bindErr != nil {
		return bindErr
	}
	var existing string
	err := s.DB().QueryRowContext(ctx, `select verifier from transport_key_verifier where id=1`).Scan(&existing)
	if err == nil {
		if existing != box.Verifier() {
			return errors.New("transport encryption key differs from the stored key; restore the original key")
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	rows, err := s.DB().QueryContext(ctx, `select payload,result from transport_outbox_messages union all select NULL,result from transport_processed_messages`)
	if err != nil {
		return err
	}
	found, verified := false, false
	for rows.Next() {
		var input, output binaryPayload
		if err := rows.Scan(&input, &output); err != nil {
			rows.Close()
			return err
		}
		for _, raw := range [][]byte{input, output} {
			if strings.HasPrefix(string(raw), "enc:") {
				found = true
				if _, e := box.Decrypt(raw); e == nil {
					verified = true
				}
			}
		}
		if verified {
			break
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if found && !verified {
		return errors.New("cannot verify encryption key against existing transport data")
	}
	_, err = s.DB().ExecContext(ctx, rebind(`insert into transport_key_verifier(id,verifier) values(1,?) on conflict(id) do nothing`), box.Verifier())
	if err != nil {
		return err
	}
	var verifier string
	if err := s.DB().QueryRowContext(ctx, `select verifier from transport_key_verifier where id=1`).Scan(&verifier); err != nil {
		return err
	}
	if verifier != box.Verifier() {
		return errors.New("transport encryption key differs from the stored key; restore the original key")
	}
	return nil
}

var errMessageEncoding = errors.New("invalid queue binary storage type")

// database/sql otherwise silently converts text and numbers to byte slices.
type binaryPayload []byte

func (p *binaryPayload) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*p = nil
	case []byte:
		*p = append([]byte{}, v...)
	default:
		return fmt.Errorf("%w: %T", errMessageEncoding, value)
	}
	return nil
}
