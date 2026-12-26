package service

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"cuotiben/internal/ai"
	"cuotiben/internal/ima"
	"cuotiben/internal/store"
)

// setupImaTestDB 空库 + 迁移 + 少量错题/知识点测试数据。
func setupImaTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("打开内存库: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db); err != nil {
		t.Fatalf("执行迁移: %v", err)
	}
	now := time.Now().UnixMilli()
	stmts := []string{
		`INSERT INTO kg_topics(topic_id, subject, name, grade, kg_version, imported_at) VALUES
			('t_frac', 'math', '分数加法', 5, 'test', 1),
			('t_common', 'math', '通分', 5, 'test', 1)`,
		`INSERT INTO wrong_questions
			(id, subject, grade, question_type, stem, student_answer, correct_answer, root_cause, error_categories,
			 status, created_at, updated_at, review_due_at, review_stage)
			VALUES
			('q_m1', 'math', 5, 'numeric', '计算 1/2 + 1/3', '1/5', '5/6', '忘记通分', '["计算失误"]', 'confirmed', ?, ?, ?, 1),
			('q_m2', 'math', 5, 'choice', '下面哪个分数最大', 'A', 'C', '', '[]', 'mastered', ?, ?, NULL, 0)`,
		`INSERT INTO question_topics(question_id, topic_id, relation, created_at) VALUES
			('q_m1', 't_frac', 'target', 1),
			('q_m1', 't_common', 'prereq_gap', 1),
			('q_m2', 't_frac', 'target', 1)`,
	}
	if _, err := db.Exec(stmts[0]); err != nil {
		t.Fatalf("插入知识点: %v", err)
	}
	if _, err := db.Exec(stmts[1], now-1000, now-1000, now-500, now-2000, now-2000); err != nil {
		t.Fatalf("插入错题: %v", err)
	}
	if _, err := db.Exec(stmts[2]); err != nil {
		t.Fatalf("插入关联知识点: %v", err)
	}
	return db
}

// fakeImaClient 可编程的 IMA 假客户端。
type fakeImaClient struct {
	searchResults map[string][]ima.SearchItem
	searchErr     error
	searchCalls   []string
	existingNotes []ima.Note

	mediaTexts map[string]string
	mediaErr   map[string]error
	mediaCalls int
	pdfTexts   map[string]string
	pdfErr     map[string]error
	pdfCalls   int
	imported   []fakeImportCall
	appended   []fakeAppendCall
}

type fakeImportCall struct {
	title, content, folder string
}

type fakeAppendCall struct {
	noteID, content string
}

func (f *fakeImaClient) SearchKnowledge(_ context.Context, _ string, query string) ([]ima.SearchItem, error) {
	f.searchCalls = append(f.searchCalls, query)
	if f.searchErr != nil {
		return nil, f.searchErr
	}
	return f.searchResults[query], nil
}

func (f *fakeImaClient) FetchMediaText(_ context.Context, mediaID string) (string, error) {
	f.mediaCalls++
	if err := f.mediaErr[mediaID]; err != nil {
		return "", err
	}
	if text, ok := f.mediaTexts[mediaID]; ok {
		return text, nil
	}
	return "", errors.New("资料内容不是纯文本")
}

func (f *fakeImaClient) FetchPDFText(_ context.Context, mediaID string) (string, error) {
	f.pdfCalls++
	if err := f.pdfErr[mediaID]; err != nil {
		return "", err
	}
	if text, ok := f.pdfTexts[mediaID]; ok {
		return text, nil
	}
	return "", errors.New("PDF 文本提取失败")
}

func (f *fakeImaClient) ImportDoc(_ context.Context, title, content, folderName string) (string, error) {
	f.imported = append(f.imported, fakeImportCall{title, content, folderName})
	return "note_new_" + title, nil
}

func (f *fakeImaClient) AppendDoc(_ context.Context, noteID, content string) error {
	f.appended = append(f.appended, fakeAppendCall{noteID, content})
	return nil
}

func (f *fakeImaClient) SearchNote(_ context.Context, _ string) ([]ima.Note, error) {
	return f.existingNotes, nil
}

func TestSyncOutboundCreateThenAppend(t *testing.T) {
	db := setupImaTestDB(t)
	fc := &fakeImaClient{}
	ctx := context.Background()

	// 首次同步：新建笔记
	res, err := SyncOutbound(ctx, db, fc, "错题本")
	if err != nil {
		t.Fatalf("首次 SyncOutbound: %v", err)
	}
	if res.Items != 1 || len(fc.imported) != 1 || len(fc.appended) != 0 {
		t.Fatalf("首次应新建 1 篇笔记: items=%d imported=%d appended=%d", res.Items, len(fc.imported), len(fc.appended))
	}
	imp := fc.imported[0]
	wantTitle := "错题本 · " + ai.SubjectName("math") + "学习报告"
	if imp.title != wantTitle || imp.folder != "错题本" {
		t.Fatalf("笔记标题/笔记本错误: %+v", imp)
	}
	for _, want := range []string{
		"- 错题总数：2 道",
		"- 当前待复习：1 道",
		"- 已掌握：1 道",
		"分数加法（2 题）",
		"计算 1/2 + 1/3",
		"- 知识点：分数加法、通分",
		"- 我的答案：1/5",
		"- 正确答案：5/6",
		"- 错因：计算失误",
		"- 根因：忘记通分",
		"- 知识点：分数加法、通分",
		"复习中（第 2 轮）",
		"已掌握",
	} {
		if !strings.Contains(imp.content, want) {
			t.Errorf("报告缺少内容 %q", want)
		}
	}

	// 映射已保存
	var noteID string
	if err := db.QueryRow(`SELECT note_id FROM ima_notes WHERE local_key = 'subject:math'`).Scan(&noteID); err != nil {
		t.Fatalf("读取笔记映射: %v", err)
	}
	if noteID != "note_new_"+wantTitle {
		t.Fatalf("note_id 映射错误: %s", noteID)
	}

	// 第二次同步：追加到同一篇笔记，不再新建
	res2, err := SyncOutbound(ctx, db, fc, "错题本")
	if err != nil {
		t.Fatalf("第二次 SyncOutbound: %v", err)
	}
	if len(fc.imported) != 1 || len(fc.appended) != 1 {
		t.Fatalf("第二次应追加而非新建: imported=%d appended=%d", len(fc.imported), len(fc.appended))
	}
	if fc.appended[0].noteID != noteID || !strings.Contains(fc.appended[0].content, "同步时间") {
		t.Fatalf("追加内容错误: %+v", fc.appended[0])
	}
	if !strings.Contains(res2.Details[0], "已追加") {
		t.Errorf("详情应说明已追加: %v", res2.Details)
	}

	// 同步日志有 2 条成功记录
	var logCount int
	var summary string
	if err := db.QueryRow(`SELECT COUNT(*) FROM ima_sync_logs WHERE direction = 'outbound' AND status = 'success'`).Scan(&logCount); err != nil {
		t.Fatalf("统计同步日志: %v", err)
	}
	if logCount != 2 {
		t.Fatalf("应有 2 条成功日志，got %d", logCount)
	}
	if err := db.QueryRow(`SELECT summary FROM ima_sync_logs ORDER BY id DESC LIMIT 1`).Scan(&summary); err != nil {
		t.Fatalf("读取日志: %v", err)
	}
	if !strings.Contains(summary, "成功 1") {
		t.Errorf("日志摘要错误: %s", summary)
	}
}

func TestSyncOutboundFindExistingNoteByTitle(t *testing.T) {
	db := setupImaTestDB(t)
	title := "错题本 · " + ai.SubjectName("math") + "学习报告"
	fc := &fakeImaClient{existingNotes: []ima.Note{
		{NoteID: "note_other", Title: "别的笔记"},
		{NoteID: "note_old", Title: title},
	}}
	res, err := SyncOutbound(context.Background(), db, fc, "错题本")
	if err != nil {
		t.Fatalf("SyncOutbound: %v", err)
	}
	if len(fc.imported) != 0 || len(fc.appended) != 1 || fc.appended[0].noteID != "note_old" {
		t.Fatalf("应复用同名笔记追加: imported=%d appended=%+v", len(fc.imported), fc.appended)
	}
	if !strings.Contains(res.Details[0], "已追加") {
		t.Errorf("详情应说明已追加: %v", res.Details)
	}
}

func TestSyncOutboundEmptyDB(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("打开内存库: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db); err != nil {
		t.Fatalf("执行迁移: %v", err)
	}
	fc := &fakeImaClient{}
	res, err := SyncOutbound(context.Background(), db, fc, "错题本")
	if err != nil {
		t.Fatalf("空库 SyncOutbound: %v", err)
	}
	if res.Items != 0 || len(fc.imported) != 0 || !strings.Contains(res.Summary, "暂无错题") {
		t.Fatalf("空库应不推送: %+v", res)
	}
}

func TestSyncInboundCachesAndUpserts(t *testing.T) {
	db := setupImaTestDB(t)
	fc := &fakeImaClient{searchResults: map[string][]ima.SearchItem{
		"分数加法": {
			{MediaID: "m1", Title: "分数加法讲解", HighlightContent: "同分母<em>分数</em>相加，分母不变"},
			{MediaID: "m2", Title: "异分母分数加法", HighlightContent: "先通分再相加"},
			{MediaID: "", Title: "无 media_id 应忽略"},
		},
	}}
	ctx := context.Background()

	// 不传关键词：自动取错题关联知识点（分数加法）
	res, err := SyncInbound(ctx, db, fc, "kb_1", nil)
	if err != nil {
		t.Fatalf("SyncInbound: %v", err)
	}
	if len(fc.searchCalls) != 1 || fc.searchCalls[0] != "分数加法" {
		t.Fatalf("应自动用知识点关键词检索: %v", fc.searchCalls)
	}
	if res.Items != 2 || !strings.Contains(res.Summary, "缓存 2 条") {
		t.Fatalf("入站结果错误: %+v", res)
	}
	var snippet string
	if err := db.QueryRow(`SELECT snippet FROM ima_knowledge WHERE media_id = 'm1'`).Scan(&snippet); err != nil {
		t.Fatalf("读取缓存: %v", err)
	}
	if snippet != "同分母分数相加，分母不变" {
		t.Fatalf("高亮标签应剥离，got %q", snippet)
	}

	// 重复同步：幂等更新不重复插入
	if _, err := SyncInbound(ctx, db, fc, "kb_1", []string{"分数加法"}); err != nil {
		t.Fatalf("重复 SyncInbound: %v", err)
	}
	var cnt int
	if err := db.QueryRow(`SELECT COUNT(*) FROM ima_knowledge`).Scan(&cnt); err != nil {
		t.Fatalf("统计缓存: %v", err)
	}
	if cnt != 2 {
		t.Fatalf("重复同步不应重复插入，got %d", cnt)
	}
}

func TestSyncInboundFallbackFetchMediaText(t *testing.T) {
	db := setupImaTestDB(t)
	fc := &fakeImaClient{
		searchResults: map[string][]ima.SearchItem{
			"分数加法": {
				// Markdown 资料无高亮片段 → 补抓正文，摘要取关键词附近
				{MediaID: "m_md", Title: "分数加法教材整理", MediaType: 7},
				// PDF 资料无高亮片段 → 不抓正文，仅保留标题
				{MediaID: "m_pdf", Title: "人教版数学五年级上册.pdf", MediaType: 1},
			},
		},
		mediaTexts: map[string]string{
			"m_md": "第一章 分数\n" + strings.Repeat("背景介绍。", 80) + "分数加法的法则是先通分再按同分母相加。" + strings.Repeat("后续内容。", 80),
		},
	}
	ctx := context.Background()
	if _, err := SyncInbound(ctx, db, fc, "kb_1", []string{"分数加法"}); err != nil {
		t.Fatalf("SyncInbound: %v", err)
	}
	if fc.mediaCalls != 1 {
		t.Fatalf("仅 Markdown 资料应抓正文，调用次数 got %d", fc.mediaCalls)
	}
	var mdSnippet, pdfSnippet string
	if err := db.QueryRow(`SELECT snippet FROM ima_knowledge WHERE media_id = 'm_md'`).Scan(&mdSnippet); err != nil {
		t.Fatalf("读 Markdown 缓存: %v", err)
	}
	if !strings.Contains(mdSnippet, "分数加法的法则") || !strings.HasPrefix(mdSnippet, "…") {
		t.Fatalf("摘要应包含关键词附近内容并带省略号: %q", mdSnippet)
	}
	if err := db.QueryRow(`SELECT snippet FROM ima_knowledge WHERE media_id = 'm_pdf'`).Scan(&pdfSnippet); err != nil {
		t.Fatalf("读 PDF 缓存: %v", err)
	}
	if pdfSnippet != "" {
		t.Fatalf("PDF 不应抓正文，snippet 应为空: %q", pdfSnippet)
	}
}

func TestSyncInboundPDFSnippet(t *testing.T) {
	db := setupImaTestDB(t)
	fc := &fakeImaClient{
		searchResults: map[string][]ima.SearchItem{
			"分数加法": {
				{MediaID: "pdf_1", Title: "义务教育教科书·数学五年级上册.pdf", MediaType: 1},
				{MediaID: "pdf_2", Title: "第二份教材.pdf", MediaType: 1},
				{MediaID: "pdf_3", Title: "第三份教材.pdf", MediaType: 1},
			},
		},
		pdfTexts: map[string]string{
			"pdf_1": strings.Repeat("前情提要。", 120) + "同分母的分数加法：分母不变，分子相加。" + strings.Repeat("后文。", 120),
			"pdf_2": "另一本教材的分数加法讲解。",
			"pdf_3": "不应被解析的第三份 PDF。",
		},
	}
	ctx := context.Background()
	if _, err := SyncInbound(ctx, db, fc, "kb_1", []string{"分数加法"}); err != nil {
		t.Fatalf("SyncInbound: %v", err)
	}
	// 单次同步最多解析 2 份 PDF
	if fc.pdfCalls != 2 {
		t.Fatalf("PDF 解析次数应受上限控制为 2，got %d", fc.pdfCalls)
	}
	var s1, s3 string
	if err := db.QueryRow(`SELECT snippet FROM ima_knowledge WHERE media_id = 'pdf_1'`).Scan(&s1); err != nil {
		t.Fatalf("读 pdf_1 缓存: %v", err)
	}
	if !strings.Contains(s1, "同分母的分数加法") || !strings.HasPrefix(s1, "…") {
		t.Fatalf("PDF 摘要应包含关键词附近内容并带省略号: %q", s1)
	}
	if err := db.QueryRow(`SELECT snippet FROM ima_knowledge WHERE media_id = 'pdf_3'`).Scan(&s3); err != nil {
		t.Fatalf("读 pdf_3 缓存: %v", err)
	}
	if s3 != "" {
		t.Fatalf("超出上限的 PDF 不应解析: %q", s3)
	}
}

func TestSyncInboundFailureLogged(t *testing.T) {
	db := setupImaTestDB(t)
	fc := &fakeImaClient{searchErr: errors.New("IMA 接口错误(20004): apiKey 鉴权失败")}
	_, err := SyncInbound(context.Background(), db, fc, "kb_1", []string{"分数加法"})
	if err == nil {
		t.Fatal("全部关键词失败应返回错误")
	}
	var status, errMsg string
	if err := db.QueryRow(`SELECT status, error FROM ima_sync_logs ORDER BY id DESC LIMIT 1`).Scan(&status, &errMsg); err != nil {
		t.Fatalf("读取同步日志: %v", err)
	}
	if status != "failed" || !strings.Contains(errMsg, "20004") {
		t.Fatalf("失败日志错误: status=%s err=%s", status, errMsg)
	}
}

func TestBuildKnowledgeReference(t *testing.T) {
	db := setupImaTestDB(t)
	now := time.Now().UnixMilli()
	if _, err := db.Exec(`INSERT INTO ima_knowledge(id, media_id, title, snippet, knowledge_base_id, keyword, synced_at)
		VALUES ('k1', 'm1', '分数加法讲解', '同分母分数相加，分母不变', 'kb_1', '分数加法', ?)`, now); err != nil {
		t.Fatalf("插入缓存: %v", err)
	}
	ref := BuildKnowledgeReference(context.Background(), db, []string{"分数加法"})
	if !strings.Contains(ref, "《分数加法讲解》") || !strings.Contains(ref, "同分母分数相加") {
		t.Fatalf("参考资料检索错误: %q", ref)
	}
	if got := BuildKnowledgeReference(context.Background(), db, []string{"无关知识点"}); got != "" {
		t.Fatalf("无命中应返回空串，got %q", got)
	}
	if got := BuildKnowledgeReference(context.Background(), db, nil); got != "" {
		t.Fatalf("空关键词应返回空串，got %q", got)
	}
}
