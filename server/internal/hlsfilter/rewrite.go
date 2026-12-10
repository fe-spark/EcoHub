package hlsfilter

import "strings"

func rewriteURIAttributes(line, baseURL string, rewriteFn func(string) string) string {
	return reUriAttr.ReplaceAllStringFunc(line, func(m string) string {
		sub := reUriAttr.FindStringSubmatch(m)
		if len(sub) != 4 {
			return m
		}
		abs := resolveURLRef(baseURL, sub[2])
		if rewriteFn != nil {
			abs = rewriteFn(abs)
		}
		return sub[1] + abs + sub[3]
	})
}

// AbsolutizePlaylist 将播放列表中的相对切片、KEY/MAP URI 全部转为绝对地址。
func AbsolutizePlaylist(text, baseURL string) string {
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	trailing := reTrailingEol.MatchString(text)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			out = append(out, rewriteURIAttributes(line, baseURL, nil))
		} else {
			out = append(out, resolveURLRef(baseURL, line))
		}
	}
	res := strings.Join(out, eol)
	if trailing {
		res += eol
	}
	return res
}

// RewriteMasterPlaylist 将 Master Playlist 中的子清单与独立媒体轨道 URI 重写为清洗地址。
func RewriteMasterPlaylist(text, baseURL string, wrapSubURL func(string) string) string {
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	trailing := reTrailingEol.MatchString(text)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	expectStreamURI := false

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if reStreamInf.MatchString(line) {
				expectStreamURI = true
			}
			if reMediaTag.MatchString(line) {
				out = append(out, rewriteURIAttributes(line, baseURL, wrapSubURL))
			} else {
				out = append(out, rewriteURIAttributes(line, baseURL, nil))
			}
			continue
		}
		abs := resolveURLRef(baseURL, line)
		if expectStreamURI {
			expectStreamURI = false
			if wrapSubURL != nil {
				abs = wrapSubURL(abs)
			}
		}
		out = append(out, abs)
	}

	res := strings.Join(out, eol)
	if trailing {
		res += eol
	}
	return res
}
