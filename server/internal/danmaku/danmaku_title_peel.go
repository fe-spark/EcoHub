package danmaku

import (
	"regexp"
	"strconv"
	"strings"
)

// 末尾装饰只从标题尾巴往回剥。搜索关键词的清洗另走 cleanSearchTitle，那边会去掉任意位置的括号。
var (
	trailingBracketSourceRe = regexp.MustCompile(`(?i)([\])】])\s*(?:from|来源[:：]?)\s*([a-z0-9_\-\x{4e00}-\x{9fa5}]+)\s*$`)
	trailingKnownSourceRe   = regexp.MustCompile(`(?i)[\s\-_·]+(?:来源[:：]?\s*([a-z0-9_\-\x{4e00}-\x{9fa5}]+)|from\s+(360|qq|tencent|iqiyi|qiyi|youku|mgtv|mango|bilibili|bili|acfun|sohu|letv|leshi|pptv|migu|xigua|1905|cctv|cntv|hanju|renren|rr|douban))\s*$`)
	trailingBracketYrRe     = regexp.MustCompile(`[\s\-_·/]*[\[【(]\s*((?:19|20)\d{2})\s*[\]】)]\s*$`)
	trailingCategoryRe      = regexp.MustCompile(`(?i)[\s\-_·/]*[\[【(]\s*((?:(?:国|日|美|韩|港|台|陆|泰|英|法|印|国产|内地|大陆|港台|欧美|日韩|海外|华语|中国|日本|美国|韩国|英国|法国|印度|网络|院线|古装|悬疑|喜剧|爱情|动作|科幻|恐怖|战争|犯罪|剧情|伦理|文艺|灾难|惊悚|武侠|历史|奇幻|冒险|家庭|青春|励志|音乐|歌舞|传记|西部|动画|纪录|少儿|微)?(?:电视剧|电影|动漫|动画|番剧|剧集|综艺|纪录片|短剧|网剧|少儿|布袋戏|特摄))|(?:(?:国|日|美|韩|港|台|陆|泰|英|法|印|国产|内地|大陆|港台|欧美|日韩|海外|华语|中国|日本|美国|韩国|古装|悬疑|喜剧|爱情|动作|科幻|恐怖|战争|犯罪|剧情|伦理|文艺|灾难|惊悚|武侠|历史|奇幻|冒险|家庭|青春|励志|音乐|歌舞|传记|西部|动画|动漫)(?:剧|漫|片))|(?:playlet|movie|film|tv(?:\s*series)?|drama|anime|cartoon|variety|documentary))\s*[\]】)]\s*$`)
	trailingTechLangRe      = regexp.MustCompile(`(?i)[\s\-_·/]*(?:[\[【(]\s*(?:4k|8k|2160p|1080p|720p|480p|hd|bd|bdrip|bluray|web-?dl|uhd|国语|国漫|中字|双字|中英双字|双语|普通话|粤语|英语|日语|韩语|原声|高清|超清|蓝光)\s*[\]】)]|\b(?:4k|8k|2160p|1080p|720p|480p|h264|h265|x264|x265|hevc|hd|bd)\b|(?:国语|中字|双字|普通话|粤语))\s*$`)
	trailingEditionRe       = regexp.MustCompile(`(?i)[\s\-_·/]*(?:[\[【(]\s*(dvd版|tv版|网络版|未删减版|无删减版|完整版|加长版|修复版|重制版|重置版|蓝光版|抢先版|先行版|公映版|导演剪辑版)\s*[\]】)]|(dvd版|tv版|网络版|未删减版|无删减版|完整版|加长版|修复版|重制版|重置版|蓝光版|抢先版|先行版|公映版|导演剪辑版))\s*$`)
)

func peelTrailingDecorations(cur string, info *danmakuTitleInfo) (string, []string) {
	var editions []string
	for {
		prev := cur
		cur = peelBracketSource(cur, info)
		cur = peelKnownSource(cur, info)
		cur = peelCategory(cur, info)
		cur = peelYear(cur, info)
		cur = peelCut(trailingTechLangRe, cur, true)
		cur = peelEdition(cur, info, &editions)
		cur = strings.TrimRight(cur, titleSeparators)
		if cur == prev {
			break
		}
	}
	return cur, editions
}

func peelBracketSource(cur string, info *danmakuTitleInfo) string {
	m := trailingBracketSourceRe.FindStringSubmatchIndex(cur)
	if len(m) != 6 {
		return cur
	}
	if info.SourceTag == "" && m[4] >= 0 {
		info.SourceTag = strings.TrimSpace(cur[m[4]:m[5]])
	}
	// m[3] 停在闭合括号上，括号本身还属于分类，留给下一刀。
	return strings.TrimSpace(cur[:m[3]])
}

func peelKnownSource(cur string, info *danmakuTitleInfo) string {
	m := trailingKnownSourceRe.FindStringSubmatchIndex(cur)
	if len(m) != 6 {
		return cur
	}
	tag := ""
	if m[2] >= 0 && m[3] > m[2] {
		tag = cur[m[2]:m[3]]
	} else if m[4] >= 0 && m[5] > m[4] {
		tag = cur[m[4]:m[5]]
	}
	if tag != "" && info.SourceTag == "" {
		info.SourceTag = strings.TrimSpace(tag)
	}
	return strings.TrimSpace(cur[:m[0]])
}

func peelCategory(cur string, info *danmakuTitleInfo) string {
	m := trailingCategoryRe.FindStringSubmatchIndex(cur)
	if len(m) < 4 {
		return cur
	}
	candidate := strings.TrimSpace(cur[:m[0]])
	if candidate == "" {
		return cur
	}
	if info.Category == "" && m[2] >= 0 && m[3] > m[2] {
		info.Category = strings.ToLower(cur[m[2]:m[3]])
	}
	return candidate
}

func peelYear(cur string, info *danmakuTitleInfo) string {
	m := trailingBracketYrRe.FindStringSubmatchIndex(cur)
	if len(m) < 4 {
		return cur
	}
	candidate := strings.TrimSpace(cur[:m[0]])
	if candidate == "" {
		return cur
	}
	if info.Year == 0 {
		info.Year, _ = strconv.Atoi(cur[m[2]:m[3]])
	}
	return candidate
}

// peelCut 切掉末尾整段。keepBody 为真时，切完没有剩余正文就不动。
func peelCut(re *regexp.Regexp, cur string, keepBody bool) string {
	m := re.FindStringSubmatchIndex(cur)
	if len(m) < 2 {
		return cur
	}
	candidate := strings.TrimSpace(cur[:m[0]])
	if keepBody && candidate == "" {
		return cur
	}
	return candidate
}

func peelEdition(cur string, info *danmakuTitleInfo, editions *[]string) string {
	m := trailingEditionRe.FindStringSubmatchIndex(cur)
	if len(m) < 6 {
		return cur
	}
	candidate := strings.TrimSpace(cur[:m[0]])
	if candidate == "" {
		return cur
	}
	tag := ""
	if m[2] >= 0 && m[3] > m[2] {
		tag = cur[m[2]:m[3]]
	} else if m[4] >= 0 && m[5] > m[4] {
		tag = cur[m[4]:m[5]]
	}
	if tag == "" {
		return cur
	}
	info.EditionTags = appendUniqueStr(info.EditionTags, tag)
	*editions = append(*editions, tag)
	return candidate
}

func joinEditions(base string, editions []string) string {
	for i := len(editions) - 1; i >= 0; i-- {
		base += " " + editions[i]
	}
	return base
}

func appendUniqueStr(list []string, item string) []string {
	for _, v := range list {
		if v == item {
			return list
		}
	}
	return append(list, item)
}
