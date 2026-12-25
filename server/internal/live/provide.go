package live

import (
	"fmt"
	"io"
	"net/url"
	"strings"

	"server/internal/mediaproxy"
	"server/internal/model"
)

func filterPayloadForProvide(payload model.LiveChannelsPayload, group string) model.LiveChannelsPayload {
	grp := strings.TrimSpace(group)
	if grp == "" {
		return payload
	}
	channels := make([]model.LiveChannelVO, 0, len(payload.Channels))
	groupCount := make(map[string]int, len(payload.Groups))
	for _, ch := range payload.Channels {
		if ch.GroupName != grp {
			continue
		}
		channels = append(channels, ch)
		groupCount[ch.GroupName]++
	}
	groups := make([]model.LiveGroupVO, 0, len(payload.Groups))
	for _, g := range payload.Groups {
		if cnt := groupCount[g.Name]; cnt > 0 {
			groups = append(groups, model.LiveGroupVO{Name: g.Name, Count: cnt})
		}
	}
	return model.LiveChannelsPayload{Groups: groups, Channels: channels}
}

var (
	lineBreakReplacer = strings.NewReplacer("\r", " ", "\n", " ")
	txtFieldReplacer  = strings.NewReplacer("\r", " ", "\n", " ", ",", "，")
)

func writeProvideLivePayload(w io.Writer, payload model.LiveChannelsPayload, format, siteBaseURL, epgURL, provideKey string) error {
	if strings.EqualFold(strings.TrimSpace(format), model.LiveSourceKindM3U) {
		if strings.TrimSpace(epgURL) != "" {
			if _, err := fmt.Fprintf(w, "#EXTM3U x-tvg-url=%q\n", epgURL); err != nil {
				return err
			}
		} else {
			if _, err := io.WriteString(w, "#EXTM3U\n"); err != nil {
				return err
			}
		}
		base := strings.TrimRight(strings.TrimSpace(siteBaseURL), "/")
		keySuffix := ""
		if cleanKey := strings.TrimSpace(provideKey); cleanKey != "" {
			keySuffix = "?key=" + url.QueryEscape(cleanKey)
		}
		for _, ch := range payload.Channels {
			displayName := strings.TrimSpace(lineBreakReplacer.Replace(ch.Name))
			tvgName := strings.TrimSpace(lineBreakReplacer.Replace(ch.TvgName))
			if tvgName == "" {
				tvgName = displayName
			}
			logo := ch.Logo
			if strings.HasPrefix(logo, "/api/live/logo/") && base != "" {
				logo = base + logo + keySuffix
			} else if !strings.HasPrefix(logo, "/api/live/logo/") {
				logo = mediaproxy.WrapMediaURL(logo)
			}
			for _, st := range ch.Streams {
				if _, err := fmt.Fprintf(
					w,
					"#EXTINF:-1 tvg-id=%q tvg-name=%q tvg-logo=%q group-title=%q,%s\n%s\n",
					strings.TrimSpace(lineBreakReplacer.Replace(ch.TvgID)),
					tvgName,
					logo,
					strings.TrimSpace(lineBreakReplacer.Replace(ch.GroupName)),
					displayName,
					st.URL,
				); err != nil {
					return err
				}
			}
		}
		return nil
	}

	channelsByGroup := make(map[string][]model.LiveChannelVO, len(payload.Groups))
	for _, ch := range payload.Channels {
		channelsByGroup[ch.GroupName] = append(channelsByGroup[ch.GroupName], ch)
	}
	for i, grp := range payload.Groups {
		if i > 0 {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintf(w, "%s,#genre#\n", strings.TrimSpace(txtFieldReplacer.Replace(grp.Name))); err != nil {
			return err
		}
		for _, ch := range channelsByGroup[grp.Name] {
			safeName := strings.TrimSpace(txtFieldReplacer.Replace(ch.Name))
			for _, st := range ch.Streams {
				if _, err := fmt.Fprintf(w, "%s,%s\n", safeName, st.URL); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

