package user

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"

	"time"

	"server/internal/config"

	"server/internal/model"

	"gorm.io/gorm"
)

var viewerInviteAlphabet = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ")

func viewerInviteDigest(code string) string {
	mac := hmac.New(sha256.New, []byte(config.JwtSecret))
	mac.Write([]byte("ecohub-viewer-invite-lookup:" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

func viewerInviteCipher() (cipher.AEAD, error) {
	return viewerSecretCipher("ecohub-viewer-invite-storage:")
}

func viewerSecretCipher(purpose string) (cipher.AEAD, error) {
	key := sha256.Sum256([]byte(purpose + config.JwtSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func newViewerInvite(maxUses int, expiresAt *time.Time) (model.ViewerInvite, string, error) {
	var random [5]byte
	if _, err := rand.Read(random[:]); err != nil {
		return model.ViewerInvite{}, "", err
	}
	code := viewerInviteAlphabet.EncodeToString(random[:])
	invite := model.ViewerInvite{Digest: viewerInviteDigest(code), MaxUses: maxUses, ExpiresAt: expiresAt}
	aead, err := viewerInviteCipher()
	if err != nil {
		return model.ViewerInvite{}, "", err
	}
	invite.EncryptedCode = aead.Seal(nil, nil, []byte(code), []byte(invite.Digest))
	return invite, code, nil
}

func decryptViewerInvite(invite model.ViewerInvite) (string, error) {
	aead, err := viewerInviteCipher()
	if err != nil {
		return "", err
	}
	code, err := aead.Open(nil, nil, invite.EncryptedCode, []byte(invite.Digest))
	return string(code), err
}

func viewerInviteAvailability(invite model.ViewerInvite, now time.Time) (string, string) {
	if invite.Revoked {
		return "revoked", ""
	}
	if invite.ExpiresAt != nil && !invite.ExpiresAt.After(now) {
		return "expired", ""
	}
	if invite.Uses >= invite.MaxUses {
		return "used", ""
	}
	if invite.InvalidatedAt != nil {
		return "unavailable", ""
	}
	if len(invite.EncryptedCode) == 0 {
		return "active", ""
	}
	code, err := decryptViewerInvite(invite)
	if err != nil {
		return "unavailable", ""
	}
	return "active", code
}

func cleanupViewerInvites(conn *gorm.DB, now time.Time) error {
	var count int64
	return cleanInvites(conn, now, 30, &count)
}
func cleanInvites(conn *gorm.DB, now time.Time, days int, count *int64) error {
	var rows []model.ViewerInvite
	err := conn.Where("invalidated_at IS NULL AND (expires_at IS NULL OR expires_at > ?)", now).FindInBatches(&rows, cleanupBatch, func(tx *gorm.DB, _ int) error {
		var ids []uint
		for _, invite := range rows {
			if status, _ := viewerInviteAvailability(invite, now); status != "active" {
				ids = append(ids, invite.ID)
			}
		}
		if len(ids) == 0 {
			return nil
		}
		return tx.Model(&model.ViewerInvite{}).Where("id IN ? AND invalidated_at IS NULL", ids).UpdateColumn("invalidated_at", now).Error
	}).Error
	if err != nil {
		return err
	}
	cutoff := now.AddDate(0, 0, -days)
	return deleteBatches(conn.Where("(expires_at < ? OR invalidated_at < ?)", cutoff, cutoff), "id", &model.ViewerInvite{}, count)
}
