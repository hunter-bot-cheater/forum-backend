package article

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"forum-backend/internal/domain"
	"forum-backend/internal/model"
)

// maxArticleBoards 是一篇文章能引用的板块数上限。
//
// 三个够写「本讲用到的资料」「作业」「参考答案」这类真实引用了；
// 放开会让详情页变成一张板块目录，把正文挤到下面。
const maxArticleBoards = 3

// normalizeArticleBoards 去重、限数并校验板块确实存在，返回要写入的 id 序列。
//
// 校验放在事务外：查一次 boards 表只为给出「板块不存在」这句准确的报错，
// 真正的写入仍然在事务里，因为一次引用替换只该有一次原子提交。
//
// 静默丢掉不存在的 id 是不可接受的：作者选了板块却保存成功，之后文章里没有引用，
// 他会以为是自己点错了，反复保存也修不好。宁可回 400 让他重选。
func (s *ArticleService) normalizeArticleBoards(ctx context.Context, ids []uint) ([]uint, error) {
	out := make([]uint, 0, len(ids))
	seen := make(map[uint]struct{}, len(ids))
	for _, id := range ids {
		// 0 是「没选」在前端序列化时的常见值，直接跳过而不是报错。
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, nil
	}
	if len(out) > maxArticleBoards {
		return nil, fmt.Errorf("%w: at most %d referenced boards", domain.ErrInvalidInput, maxArticleBoards)
	}

	// 模型带 gorm.DeletedAt，这条 Count 自动带上 deleted_at IS NULL：
	// 指着已删板块的引用同样算「不存在」。
	var found int64
	if err := s.db.WithContext(ctx).Model(&model.Board{}).Where("id IN ?", out).Count(&found).Error; err != nil {
		return nil, fmt.Errorf("check referenced boards: %w", err)
	}
	if int(found) != len(out) {
		return nil, fmt.Errorf("%w: referenced board not found", domain.ErrInvalidInput)
	}
	return out, nil
}

// replaceArticleBoards 把某篇文章的引用整体换成 boardIDs，调用方负责提供事务。
//
// 与标签同样是「先删再写」：编辑时引用可能变少，逐条比对要处理三种情况，
// 而这里最多三行，整体替换更简单，也不会漏掉「把 A 换成 B」这种顺序变化。
func replaceArticleBoards(tx *gorm.DB, articleID uint, boardIDs []uint) error {
	if err := tx.Where("article_id = ?", articleID).Delete(&model.ArticleBoard{}).Error; err != nil {
		return fmt.Errorf("clear boards of article %d: %w", articleID, err)
	}
	if len(boardIDs) == 0 {
		return nil
	}

	rows := make([]model.ArticleBoard, 0, len(boardIDs))
	for _, boardID := range boardIDs {
		rows = append(rows, model.ArticleBoard{ArticleID: articleID, BoardID: boardID})
	}
	if err := tx.Create(&rows).Error; err != nil {
		return fmt.Errorf("link boards to article %d: %w", articleID, err)
	}
	return nil
}

// boardsOf 一次查回一批文章引用的板块（含资料数），返回 article_id → 引用列表。
//
// 分三步查而不是一条三表 JOIN：板块数量极少，三条按主键/索引的查询各自都很小，
// 而一条带子查询的 JOIN 会把「资料计数」这种聚合放进文章详情的主查询里，
// 读起来也难改（以后要给引用加排序或过滤，改 JOIN 比改三步麻烦得多）。
func (s *ArticleService) boardsOf(ctx context.Context, articleIDs []uint) (map[uint][]model.BoardRef, error) {
	result := make(map[uint][]model.BoardRef, len(articleIDs))
	if len(articleIDs) == 0 {
		return result, nil
	}

	type linkRow struct {
		ArticleID uint
		BoardID   uint
	}
	links := make([]linkRow, 0, len(articleIDs))
	err := s.db.WithContext(ctx).
		Table("article_boards").
		Select("article_id, board_id").
		Where("article_id IN ?", articleIDs).
		// 按写入顺序排：作者选板块的顺序就是他心里的顺序，重排会让卡片乱跳。
		Order("article_id ASC, created_at ASC, board_id ASC").
		Scan(&links).Error
	if err != nil {
		return nil, fmt.Errorf("load board links of articles %v: %w", articleIDs, err)
	}
	if len(links) == 0 {
		return result, nil
	}

	boardIDs := make([]uint, 0, len(links))
	for _, link := range links {
		boardIDs = append(boardIDs, link.BoardID)
	}

	// 板块被删（软删）时这里查不到，那条引用就不渲染：
	// 与其显示一个点进去 404 的卡片，不如不显示。
	boards := make([]model.Board, 0, len(boardIDs))
	if err := s.db.WithContext(ctx).Select("id", "name").Where("id IN ?", boardIDs).Find(&boards).Error; err != nil {
		return nil, fmt.Errorf("load referenced boards: %w", err)
	}
	names := make(map[uint]string, len(boards))
	for _, b := range boards {
		names[b.ID] = b.Name
	}

	// 资料数现算：与板块列表用的是同一条子查询口径（只数未删的）。
	type countRow struct {
		BoardID uint
		Total   int64
	}
	counts := make([]countRow, 0, len(boardIDs))
	err = s.db.WithContext(ctx).
		Table("resources").
		Select("board_id, COUNT(*) AS total").
		Where("board_id IN ? AND deleted_at IS NULL", boardIDs).
		Group("board_id").
		Scan(&counts).Error
	if err != nil {
		return nil, fmt.Errorf("count board resources: %w", err)
	}
	resourceCounts := make(map[uint]int64, len(counts))
	for _, c := range counts {
		resourceCounts[c.BoardID] = c.Total
	}

	for _, link := range links {
		name, ok := names[link.BoardID]
		if !ok {
			continue
		}
		result[link.ArticleID] = append(result[link.ArticleID], model.BoardRef{
			ID:            link.BoardID,
			Name:          name,
			ResourceCount: resourceCounts[link.BoardID],
		})
	}
	return result, nil
}

// fillBoards 给一批文章补上引用列表，空结果统一写成空切片。
//
// 与标签同理：nil 会序列化成 null，前端就得同时处理 null 与 []。
func (s *ArticleService) fillBoards(ctx context.Context, articles []*model.Article) error {
	if len(articles) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(articles))
	for _, a := range articles {
		ids = append(ids, a.ID)
	}
	byArticle, err := s.boardsOf(ctx, ids)
	if err != nil {
		return err
	}
	for _, a := range articles {
		refs := byArticle[a.ID]
		if refs == nil {
			refs = []model.BoardRef{}
		}
		a.Boards = refs
	}
	return nil
}
