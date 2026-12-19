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
	if err := conn.Model(&model.ViewerInvite{}).
		Where("invalidated_at IS NULL AND (revoked = ? OR uses >= max_uses)", true).
		UpdateColumn("invalidated_at", now).Error; err != nil {
		return err
	}
	cutoff := now.AddDate(0, 0, -days)
	return deleteBatches(conn.Where("(expires_at < ? OR invalidated_at < ?)", cutoff, cutoff), "id", &model.ViewerInvite{}, count)
}
