package user

import (
	"bytes"
	"fmt"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"server/internal/httpx"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/utils"

	"errors"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"server/internal/infra/db"
)

const avatarMaxBytes = 64 << 10
const avatarMaxSide = 192

func (h *UserHandler) UploadAvatar(c *gin.Context) {
	conn, uid, ok := libraryRequest(c)
	if !ok {
		return
	}
	if c.GetHeader("X-EcoHub-Account") == "" {
		dto.CustomResult(http.StatusForbidden, dto.FAILED, nil, "请从账号设置上传头像", c)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, avatarMaxBytes+4096)
	if err := c.Request.ParseMultipartForm(avatarMaxBytes + 4096); err != nil {
		dto.Failed("头像不能超过 64 KiB", c)
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	var namePtr *string
	if rawName, present := c.GetPostForm("nickName"); present {
		trimmed := strings.TrimSpace(rawName)
		if utf8.RuneCountInString(trimmed) > 64 {
			dto.Failed("昵称最多 64 个字符", c)
			return
		}
		namePtr = &trimmed
	}
	uploaded, _, err := c.Request.FormFile("avatar")
	if err != nil {
		dto.Failed("请选择头像图片", c)
		return
	}
	defer uploaded.Close()
	raw, err := io.ReadAll(io.LimitReader(uploaded, avatarMaxBytes+1))
	if err != nil || len(raw) > avatarMaxBytes {
		dto.Failed("头像不能超过 64 KiB", c)
		return
	}
	info, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil || info.Width < 1 || info.Height < 1 || info.Width > avatarMaxSide || info.Height > avatarMaxSide {
		dto.Failed("头像必须是边长不超过 192 像素的 JPEG 图片", c)
		return
	}
	picture, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		dto.Failed("无法读取头像图片", c)
		return
	}
	var clean bytes.Buffer
	if err := jpeg.Encode(&clean, picture, &jpeg.Options{Quality: 83}); err != nil || clean.Len() > avatarMaxBytes {
		dto.Failed("无法处理头像图片", c)
		return
	}
	revision, err := utils.RandomString(16)
	if err != nil {
		dto.Failed("无法保存头像，请重试", c)
		return
	}
	link := fmt.Sprintf("/api/profile-avatar/%d/%s", uid, revision)
	profile := model.UserUpdatePayload{ID: uid, NickName: namePtr, Avatar: &link}
	if email, ok := c.GetPostForm("email"); ok {
		if strings.TrimSpace(email) == "" {
			dto.Failed(errInvalidEmail.Error(), c)
			return
		}
		profile.Email = &email
		password := c.PostForm("oldPassword")
		profile.OldPassword = &password
	}
	claims, _ := httpx.CurrentClaims(c)
	actorRole := model.UserRoleViewer
	if claims != nil {
		actorRole = claims.Role
	}
	err = updateUser(conn, uid, actorRole, profile, func(tx *gorm.DB) error {
		item := model.UserAvatar{UserID: uid, Revision: revision, JPEG: clean.Bytes()}
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"revision", "jpeg"}),
		}).Create(&item).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, errInvalidEmail) || errors.Is(err, errEmailTaken) || strings.Contains(err.Error(), "原密码") {
			dto.Failed(err.Error(), c)
			return
		}
		dto.Failed("无法保存头像，请重试", c)
		return
	}
	dto.Success(gin.H{"avatar": link}, "资料已保存", c)
}

func (h *UserHandler) ServeAvatar(c *gin.Context) {
	id, valid := positiveID(c.Param("id"))
	revision := c.Param("revision")
	if !valid || len(revision) != 32 || db.Mdb == nil {
		c.Status(http.StatusNotFound)
		return
	}
	var avatar model.UserAvatar
	if err := db.Mdb.WithContext(c.Request.Context()).Where("user_id = ? AND revision = ?", id, revision).Take(&avatar).Error; err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Cache-Control", "private, max-age=86400, immutable")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "image/jpeg", avatar.JPEG)
}
