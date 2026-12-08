package banner

import (
	"context"
	"strings"

	"server/internal/film/catalog"
	"server/internal/model"
	"server/internal/model/dto"
)

// Categories 获取指定采集站可用于一键排片的一级分类（缺省取当前主站）。
func (s *BannerService) Categories(sourceID string) ([]*model.CategoryTree, error) {
	src, _, _, err := resolveBannerSource(sourceID, false)
	if err != nil {
		return nil, err
	}
	if src == nil {
		return []*model.CategoryTree{}, nil
	}
	tree, err := catalog.GetActiveCategoryTree(src.Id)
	if err != nil {
		return nil, err
	}
	if len(tree.Children) == 0 {
		return []*model.CategoryTree{}, nil
	}
	return tree.Children, nil
}

// SearchFilmsWithCursor 支持游标流式分页的采集站影片检索（缺省取当前主站）。
func (s *BannerService) SearchFilmsWithCursor(ctx context.Context, sourceID, keyword string, cursor int64, page *dto.Page) ([]BannerFilmOption, BannerFilmPaging, string, error) {
	src, _, _, err := resolveBannerSource(sourceID, false)
	if err != nil {
		return nil, BannerFilmPaging{}, "", err
	}
	if src == nil {
		var p dto.Page
		if page != nil {
			p = *page
		}
		p.Total = 0
		p.PageCount = 0
		return []BannerFilmOption{}, BannerFilmPaging{Page: p, Mode: "stream"}, "", nil
	}
	list, paging, err := SearchBannerFilmOptionsWithCursor(ctx, src.Id, strings.TrimSpace(keyword), cursor, page)
	if err != nil {
		return nil, BannerFilmPaging{}, "", err
	}
	return list, paging, src.Id, nil
}
