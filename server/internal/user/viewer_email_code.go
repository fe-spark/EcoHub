package user

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"server/internal/infra/db"
	"server/internal/mailer"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

const (
	emailCodeTTL       = 10 * time.Minute
	emailCodeCooldown  = 60 * time.Second
	emailCodeMaxFails  = 5
	emailDailyLimit    = 10
	emailIPHourlyLimit = 20

	emailCodeKeyPrefix     = "ecohub:email_code:"
	emailCodeFailKeyPrefix = "ecohub:email_code_fail:"
	emailCodeCDKeyPrefix   = "ecohub:email_cd:"
	emailDailyKeyPrefix    = "ecohub:email_day:"
	emailIPKeyPrefix       = "ecohub:email_ip:"
)

var (
	errEmailServiceUnavailable = errors.New("站点邮件服务未配置，暂无法注册")
	errInvalidEmailCode        = errors.New("请输入 6 位数字验证码")
	errEmailCodeMismatch       = errors.New("邮箱验证码错误或已过期")
	errEmailCodeTooManyFails   = errors.New("验证码错误次数过多，请重新获取")
	sendVerificationMailFn     = mailer.SendVerificationCode
	incrWithTTLScript          = redis.NewScript(`
local c = redis.call('INCR', KEYS[1])
if c == 1 or redis.call('TTL', KEYS[1]) < 0 then
	redis.call('EXPIRE', KEYS[1], ARGV[1])
end
return c`)
	decrIfPositiveScript = redis.NewScript(`
local v = tonumber(redis.call('GET', KEYS[1]) or '0')
if v > 0 then
	return redis.call('DECR', KEYS[1])
end
return 0`)
	verifyEmailCodeScript = redis.NewScript(`
local expected = redis.call('GET', KEYS[1])
if not expected then
	return -1
end
local fails = tonumber(redis.call('GET', KEYS[2]) or '0')
if fails >= tonumber(ARGV[2]) then
	redis.call('DEL', KEYS[1], KEYS[2])
	return -2
end
if expected == ARGV[1] then
	return 1
end
fails = redis.call('INCR', KEYS[2])
if fails == 1 or redis.call('TTL', KEYS[2]) < 0 then
	redis.call('EXPIRE', KEYS[2], ARGV[3])
end
if fails >= tonumber(ARGV[2]) then
	redis.call('DEL', KEYS[1], KEYS[2])
	return -2
end
return 0`)
)

func cleanupRedisContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}

func incrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	return incrWithTTLScript.Run(ctx, db.Rdb, []string{key}, int(ttl.Seconds())).Int64()
}

func generateEmailCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func isSixDigitCode(code string) bool {
	if len(code) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}

func checkInviteReadOnly(conn *gorm.DB, rawCode string) error {
	code := strings.ToUpper(strings.TrimSpace(rawCode))
	if code == "" {
		return errInvalidInvite
	}
	var invite model.ViewerInvite
	if err := conn.Where("digest = ?", tokenDigest(code)).First(&invite).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errInvalidInvite
		}
		return err
	}
	if viewerInviteStatus(invite, time.Now()) != "active" || invite.InvalidatedAt != nil {
		return errInvalidInvite
	}
	return nil
}

func reserveEmailSendQuota(ctx context.Context, email, ipKey string) error {
	if db.Rdb == nil {
		return errors.New("验证码服务暂不可用")
	}
	// 先校验 IP 每小时配额，防止超限或共享 IP 请求提前消耗目标邮箱日配额。
	ipRedisKey := emailIPKeyPrefix + ipKey
	ipCount, err := incrWithTTL(ctx, ipRedisKey, time.Hour)
	if err != nil {
		return errors.New("验证码服务暂不可用")
	}
	if ipCount > emailIPHourlyLimit {
		return errors.New("当前网络发送验证码过于频繁，请稍后再试")
	}

	cdKey := emailCodeCDKeyPrefix + email
	ok, err := db.Rdb.SetNX(ctx, cdKey, "1", emailCodeCooldown).Result()
	if err != nil {
		return errors.New("验证码服务暂不可用")
	}
	if !ok {
		return errors.New("发送过于频繁，请 60 秒后重试")
	}

	dayKey := emailDailyKeyPrefix + email
	dayCount, err := incrWithTTL(ctx, dayKey, 24*time.Hour)
	if err != nil {
		rCtx, cancel := cleanupRedisContext()
		_ = db.Rdb.Del(rCtx, cdKey).Err()
		cancel()
		return errors.New("验证码服务暂不可用")
	}
	if dayCount > emailDailyLimit {
		rollbackEmailSendQuota(email, false)
		return errors.New("该邮箱今日发送验证码已达上限")
	}
	return nil
}

func rollbackEmailSendQuota(email string, clearCodeKeys bool) {
	if db.Rdb == nil {
		return
	}
	rCtx, cancel := cleanupRedisContext()
	defer cancel()
	keys := []string{emailCodeCDKeyPrefix + email}
	if clearCodeKeys {
		keys = append(keys, emailCodeKeyPrefix+email, emailCodeFailKeyPrefix+email)
	}
	_ = db.Rdb.Del(rCtx, keys...).Err()
	// 仅在计数大于 0 时扣减，避免跨日 TTL 过期后写入无过期时间的负值键；保留 IP 小时计数以防利用失败 SMTP 刷请求。
	_ = decrIfPositiveScript.Run(rCtx, db.Rdb, []string{emailDailyKeyPrefix + email}).Err()
}

// SendRegisterEmailCode 发送注册邮箱验证码（邀请码模式下先只读校验邀请码）。
func (h *UserHandler) SendRegisterEmailCode(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if c.ContentType() != "application/json" {
		dto.CustomResult(http.StatusUnsupportedMediaType, dto.FAILED, nil, "请输入 JSON 请求", c)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	ipKey, _ := loginLimiterKeys(c, "")
	if !reserveLoginAttempts("email-code|"+ipKey, "") {
		dto.CustomResult(http.StatusTooManyRequests, dto.FAILED, nil, "发送请求过于频繁，请稍后再试", c)
		return
	}
	var req struct {
		Email      string `json:"email"`
		InviteCode string `json:"inviteCode"`
	}
	if c.ShouldBindJSON(&req) != nil {
		dto.Failed("请求参数无效", c)
		return
	}
	smtpCfg, err := repobase.GetSMTPConfig()
	if err != nil || !smtpCfg.IsReady() {
		dto.Failed(errEmailServiceUnavailable.Error(), c)
		return
	}
	conn := db.Mdb.WithContext(c.Request.Context())
	settings, err := getViewerSettings(conn)
	if err != nil {
		dto.Failed("无法读取注册设置", c)
		return
	}
	if settings.RegistrationMode == registrationClosed {
		dto.Failed(errRegistrationClosed.Error(), c)
		return
	}
	email, err := normalizeEmail(req.Email)
	if err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	if settings.RegistrationMode == registrationInvite {
		if err := checkInviteReadOnly(conn, req.InviteCode); err != nil {
			dto.Failed(err.Error(), c)
			return
		}
	}
	if err := checkEmailAvailable(conn, email, 0); err != nil {
		dto.Failed(err.Error(), c)
		return
	}

	ctx := c.Request.Context()
	if err := reserveEmailSendQuota(ctx, email, ipKey); err != nil {
		dto.Failed(err.Error(), c)
		return
	}
	code, err := generateEmailCode()
	if err != nil {
		rollbackEmailSendQuota(email, false)
		dto.Failed("无法生成验证码，请重试", c)
		return
	}
	codeKey := emailCodeKeyPrefix + email
	failKey := emailCodeFailKeyPrefix + email
	if err := db.Rdb.Set(ctx, codeKey, tokenDigest(code), emailCodeTTL).Err(); err != nil {
		rollbackEmailSendQuota(email, false)
		dto.Failed("验证码服务暂不可用", c)
		return
	}
	_ = db.Rdb.Del(ctx, failKey).Err()

	siteName := "EcoHub"
	if basic, basicErr := repobase.GetSiteBasic(); basicErr == nil && strings.TrimSpace(basic.SiteName) != "" {
		siteName = strings.TrimSpace(basic.SiteName)
	}
	if err := sendVerificationMailFn(ctx, smtpCfg, siteName, email, code); err != nil {
		rollbackEmailSendQuota(email, true)
		dto.Failed("验证码邮件发送失败，请稍后重试或联系管理员检查邮件配置", c)
		return
	}
	dto.Success(gin.H{"cooldownSeconds": int(emailCodeCooldown.Seconds())}, "验证码已发送，请查收邮箱", c)
}

func verifyEmailCodeNonDestructive(ctx context.Context, email, rawCode string) error {
	code := strings.TrimSpace(rawCode)
	if !isSixDigitCode(code) {
		return errInvalidEmailCode
	}
	if db.Rdb == nil {
		return errors.New("验证码服务暂不可用")
	}
	codeKey := emailCodeKeyPrefix + email
	failKey := emailCodeFailKeyPrefix + email
	res, err := verifyEmailCodeScript.Run(
		ctx,
		db.Rdb,
		[]string{codeKey, failKey},
		tokenDigest(code),
		emailCodeMaxFails,
		int(emailCodeTTL.Seconds()),
	).Int()
	if err != nil {
		return errors.New("验证码服务暂不可用")
	}
	switch res {
	case 1:
		return nil
	case -2:
		return errEmailCodeTooManyFails
	default:
		return errEmailCodeMismatch
	}
}

func clearEmailCode(email string) {
	if db.Rdb == nil {
		return
	}
	rCtx, cancel := cleanupRedisContext()
	defer cancel()
	_ = db.Rdb.Del(rCtx, emailCodeKeyPrefix+email, emailCodeFailKeyPrefix+email).Err()
}
