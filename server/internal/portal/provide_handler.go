package portal

import (
	"errors"
	"server/internal/mediaproxy"
	"strconv"
	"strings"

	"server/internal/middleware"
	"server/internal/model"
	"server/internal/model/dto"
	"server/internal/repobase"
	"server/internal/utils"

	"github.com/gin-gonic/gin"
)

type ProvideHandler struct{}

var ProvideHd = new(ProvideHandler)

func resolveRequestBaseURL(c *gin.Context) (string, error) {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	trustedPeer := utils.IsTrustedForwardedPeer(c.Request.RemoteAddr)
	if trustedPeer {
		if forwardedProto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); forwardedProto != "" {
			if i := strings.Index(forwardedProto, ","); i >= 0 {
				forwardedProto = strings.TrimSpace(forwardedProto[:i])
			}
			if forwardedProto != "http" && forwardedProto != "https" {
				return "", errors.New("无法解析当前请求协议")
			}
			scheme = forwardedProto
		}
	}

	host := utils.ResolveRequestHost(c.Request)
	if host != "" {
		if strings.ContainsAny(host, " \t\r\n/\\@?#") {
			return "", errors.New("无法解析当前请求域名，请检查反向代理 Host/X-Forwarded-Host 配置")
		}
		return scheme + "://" + host, nil
	}

	return "", errors.New("无法解析当前请求域名，请检查反向代理 Host/X-Forwarded-Host 配置")
}

func resolveProvideBaseURL(c *gin.Context) (string, error) {
	if basic, err := repobase.GetSiteBasic(); err == nil && basic.SiteURL != "" {
		return basic.SiteURL, nil
	}
	return resolveRequestBaseURL(c)
}

func normalizeMediaURL(raw, baseURL string) string {
	if raw == "" || baseURL == "" {
		return raw
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return mediaproxy.WrapMediaURL(raw)
	}
	if strings.HasPrefix(raw, "//") {
		if strings.HasPrefix(baseURL, "https://") {
			return mediaproxy.WrapMediaURL("https:" + raw)
		}
		return mediaproxy.WrapMediaURL("http:" + raw)
	}
	if strings.HasPrefix(raw, "/") {
		return baseURL + raw
	}
	return baseURL + "/" + raw
}

func (h *ProvideHandler) HandleProvide(c *gin.Context) {
	ac := c.Query("ac")
	t, _ := strconv.Atoi(c.DefaultQuery("t", "0"))
	// 通用分页参数提取
	paging := dto.GetPageParams(c)
	pg := paging.Current
	limit := paging.PageSize

	wd := c.Query("wd")
	h_param, _ := strconv.Atoi(c.DefaultQuery("h", "0"))
	ids := c.Query("ids")

	tid, err := strconv.Atoi(c.Query("tid"))
	if err == nil && tid > 0 {
		t = tid
	}
	cid, _ := strconv.ParseInt(c.Query("cid"), 10, 64)

	year := c.Query("year")
	area := c.Query("area")
	lang := c.Query("language")
	if lang == "" {
		lang = c.Query("lang")
	}
	plot := c.Query("plot")
	sort := c.Query("sort")

	baseURL, err := resolveProvideBaseURL(c)
	if err != nil {
		c.JSON(200, gin.H{"code": 0, "msg": err.Error()})
		return
	}

	writeProvide := func(page, pagecount, total int, list any, withRecord bool, withMeta bool) {
		body := gin.H{
			"code":      1,
			"msg":       "数据列表",
			"page":      page,
			"pagecount": pagecount,
			"limit":     strconv.Itoa(limit),
			"total":     total,
			"list":      list,
		}
		if withRecord {
			body["recordcount"] = total
		}
		if withMeta {
			classList, filters, classErr := ProvideSvc.GetClassList()
			if classErr != nil {
				c.JSON(200, gin.H{"code": 0, "msg": classErr.Error()})
				return
			}
			if classList == nil {
				classList = []model.FilmClass{}
			}
			body["class"] = classList
			body["filters"] = filters
		}
		c.JSON(200, body)
	}

	switch ac {
	case "videolist", "detail":
		if ids != "" {
			idList := strings.Split(ids, ",")
			if len(idList) > 100 {
				c.JSON(200, gin.H{"code": 0, "msg": "单次请求 ids 不能超过 100 个"})
				return
			}
			vodList, err := ProvideSvc.GetVodDetail(idList)
			if err != nil {
				c.JSON(200, gin.H{"code": 0, "msg": err.Error()})
				return
			}
			writeProvide(1, 1, len(vodList), prefixDetailPics(vodList, baseURL), false, false)
			return
		}
		page, pagecount, total, vodListSimple, err := ProvideSvc.GetVodList(t, cid, pg, wd, h_param, year, area, lang, plot, sort, limit)
		if err != nil {
			c.JSON(200, gin.H{"code": 0, "msg": err.Error()})
			return
		}
		idList := make([]string, 0, len(vodListSimple))
		for _, v := range vodListSimple {
			idList = append(idList, strconv.FormatInt(v.VodID, 10))
		}
		detailList, err := ProvideSvc.GetVodDetail(idList)
		if err != nil {
			c.JSON(200, gin.H{"code": 0, "msg": err.Error()})
			return
		}
		writeProvide(page, pagecount, total, prefixDetailPics(detailList, baseURL), true, wd == "")
	default:
		page, pagecount, total, vodList, err := ProvideSvc.GetVodList(t, cid, pg, wd, h_param, year, area, lang, plot, sort, limit)
		if err != nil {
			c.JSON(200, gin.H{"code": 0, "msg": err.Error()})
			return
		}
		writeProvide(page, pagecount, total, prefixListPics(vodList, baseURL), true, wd == "")
	}
}

func prefixListPics(list []model.FilmList, baseURL string) []model.FilmList {
	if list == nil {
		return []model.FilmList{}
	}
	if baseURL == "" || len(list) == 0 {
		return list
	}
	cloned := append([]model.FilmList(nil), list...)
	for i := range cloned {
		cloned[i].VodPic = normalizeMediaURL(cloned[i].VodPic, baseURL)
	}
	return cloned
}

func prefixDetailPics(list []model.FilmDetail, baseURL string) []model.FilmDetail {
	if list == nil {
		return []model.FilmDetail{}
	}
	if baseURL == "" || len(list) == 0 {
		return list
	}
	cloned := append([]model.FilmDetail(nil), list...)
	for i := range cloned {
		cloned[i].VodPic = normalizeMediaURL(cloned[i].VodPic, baseURL)
	}
	return cloned
}

// HandleProvideConfig 提供给 TVBox/影视仓 的一键网络配置 (config.json)。
// 对应端点：GET /api/provide/tvbox
func (h *ProvideHandler) HandleProvideConfig(c *gin.Context) {
	fallbackBaseURL, reqErr := resolveRequestBaseURL(c)
	access := middleware.AuthorizedProvideAccess(c)
	cfg, err := ProvideSvc.buildTVBoxConfig(fallbackBaseURL, access.Key, access.Mode)
	if err != nil {
		if errors.Is(err, errMissingProvideBaseURL) && reqErr != nil {
			err = reqErr
		}
		c.JSON(500, gin.H{"code": 0, "msg": err.Error()})
		return
	}
	c.JSON(200, cfg)
}

// HandleProvideApp 提供给旧版 EcoHub 原生客户端（OHOS / Android）的软件源描述配置。
//
// Deprecated: 新版客户端直接填写站点主域名并通过 /api/config/basic 探测，不再请求本接口；
// 仅为旧版 App 保留，Web 端已不再展示 App 源入口。
//
// TODO(清理旧版App源): 旧版客户端淘汰后一并删除以下内容（全局搜索该标记即可定位）：
// 1. router.go 中的 provideRoute.GET(`/app`) 路由与本处理器
// 2. provide_config_service.go 中的 buildAppSourceConfig
// 3. private_guard.go 中 ProvideKeyGuard 对 /api/provide/app 的 403 分支
// 4. analytics/ingest/event.go 中 isProvideConfigPath 与 NormalizePath 的 /api/provide/app 分支
// 5. 相关测试与 server/README.md 接口表中的对应行
func (h *ProvideHandler) HandleProvideApp(c *gin.Context) {
	fallbackBaseURL, reqErr := resolveRequestBaseURL(c)
	res, err := ProvideSvc.buildAppSourceConfig(fallbackBaseURL, middleware.AuthorizedProvideAccess(c).Key)
	if err != nil {
		if errors.Is(err, errMissingProvideBaseURL) && reqErr != nil {
			err = reqErr
		}
		c.JSON(500, gin.H{"code": 0, "msg": err.Error()})
		return
	}
	c.JSON(200, res)
}
