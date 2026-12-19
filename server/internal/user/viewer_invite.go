package user

import (
	"crypto/rand"
	"encoding/base32"
	"time"

	"server/internal/model"

	"gorm.io/gorm"
)

var viewerInviteAlphabet = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ")

func newViewerInvite(maxUses int, expiresAt *time.Time) (model.ViewerInvite, string, error) {
	var random [5]byte
	if _, err := rand.Read(random[:]); err != nil {
		return model.ViewerInvite{}, "", err
	}
	code := viewerInviteAlphabet.EncodeToString(random[:])
	invite := model.ViewerInvite{Code: code, Digest: tokenDigest(code), MaxUses: maxUses, ExpiresAt: expiresAt}
	return invite, code, nil
}

func viewerInviteStatus(invite model.ViewerInvite, now time.Time) string {
	if invite.Revoked {
		return "revoked"
	}
	if invite.ExpiresAt != nil && !invite.ExpiresAt.After(now) {
		return "expired"
	}
	if invite.Uses >= invite.MaxUses {
		return "used"
	}
	return "active"
}

func cleanInvites(conn *gorm.DB, now time.Time, days int, count *int64) error {
	var rows []model.ViewerInvite
	err := conn.Where("invalidated_at IS NULL AND (expires_at IS NULL OR expires_at > ?)", now).FindInBatches(&rows, cleanupBatch, func(tx *gorm.DB, _ int) error {
		var ids []uint
		for _, invite := range rows {
			if viewerInviteStatus(invite, now) != "active" {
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
