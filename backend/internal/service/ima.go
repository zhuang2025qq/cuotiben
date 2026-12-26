package service

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"cuotiben/internal/ai"
	"cuotiben/internal/ima"
)

// ImaSyncer IMA 同步所需的最小接口（*ima.Client 满足；测试用假实现替换）。
type ImaSyncer interface {
	SearchKnowledge(ctx context.Context, kbID, query string) ([]ima.SearchItem, error)
	FetchMediaText(ctx context.Context, mediaID string) (string, error)
	FetchPDFText(ctx context.Context, mediaID string) (string, error)
	ImportDoc(ctx context.Context, title, content, folderName string) (string, error)
	AppendDoc(ctx context.Context, noteID, content string) error
	SearchNote(ctx context.Context, title string) ([]ima.Note, error)
}

// 同步约束常量。
const (
	imaOutboundQuestionLimit = 30  // 出站报告最多列出的错题数（控制笔记长度）
	imaInboundKeywordLimit   = 12  // 入站自动取知识点关键词的上限（控制接口调用量）
	imaInboundMaxKeywords    = 20  // 手动传入关键词上限
	imaKnowledgeSnippetRunes = 400 // 缓存片段最大字符数
	imaMediaFetchPerSync     = 8   // 单次入站同步最多补抓文本正文的资料数（控制接口调用量与耗时）
	imaPDFFetchPerSync       = 2   // 单次入站同步最多解析 PDF 的数量（PDF 下载+解析较慢，严格限量）
	// 注入提示词的参考资料上限
	knowledgeRefMaxItems     = 4
	knowledgeRefSnippetRunes = 140
	knowledgeRefMaxRunes     = 600
)

// ImaSyncResult 一次同步的结果摘要。
type ImaSyncResult struct {
	Direction string   `json:"direction"` // outbound | inbound
	Summary   string   `json:"summary"`
	Items     int      `json:"items"`
	Details   []string `json:"details,omitempty"`
}

// ImaSyncLog 同步历史记录。
type ImaSyncLog struct {
	ID        int64  `json:"id"`
	Direction string `json:"direction"`
	Status    string `json:"status"`
	Summary   string `json:"summary"`
	Error     string `json:"error"`
	CreatedAt int64  `json:"created_at"`
}

// ImaKnowledgeItem 本地缓存的 IMA 参考资料。
type ImaKnowledgeItem struct {
	ID       string `json:"id"`
	MediaID  string `json:"media_id"`
	Title    string `json:"title"`
	Snippet  string `json:"snippet"`
	Keyword  string `json:"keyword"`
	SyncedAt int64  `json:"synced_at"`
}

// SyncOutbound 出站同步（项目 → IMA）：按学科生成错题本学习报告并推送为 IMA 笔记。
// 首次推送新建笔记；之后向同一篇笔记追加最新快照（避免每次产生重复笔记）。
// 只推送题目/答案/错因/知识点等文字内容，不涉及照片与本地路径。
func SyncOutbound(ctx context.Context, db *sql.DB, client ImaSyncer, folderName string) (*ImaSyncResult, error) {
	if client == nil {
		return nil, fmt.Errorf("IMA 客户端未初始化")
	}
	subjects, err := listWrongQuestionSubjects(ctx, db)
	if err != nil {
		return nil, err
	}
	res := &ImaSyncResult{Direction: "outbound"}
	if len(subjects) == 0 {
		res.Summary = "暂无错题，无可同步内容"
		logImaSync(ctx, db, "outbound", "success", res.Summary, "")
		return res, nil
	}

	now := time.Now()
	var okCount, failCount int
	var firstErr error
	for _, subject := range subjects {
		subjectName := ai.SubjectName(subject)
		title, content, berr := buildSubjectReport(ctx, db, subject, now)
		if berr != nil {
			failCount++
			if firstErr == nil {
				firstErr = berr
			}
			res.Details = append(res.Details, fmt.Sprintf("%s：生成报告失败（%v）", subjectName, berr))
			continue
		}
		action, perr := pushSubjectNote(ctx, db, client, subject, title, content, folderName, now)
		if perr != nil {
			failCount++
			if firstErr == nil {
				firstErr = perr
			}
			res.Details = append(res.Details, fmt.Sprintf("%s：推送失败（%v）", subjectName, perr))
			continue
		}
		okCount++
		res.Details = append(res.Details, fmt.Sprintf("%s：%s「%s」", subjectName, action, title))
	}
	res.Items = okCount
	res.Summary = fmt.Sprintf("推送 %d 个学科报告（成功 %d，失败 %d）", len(subjects), okCount, failCount)
	status := "success"
	if failCount > 0 {
		status = "failed"
	}
	logImaSync(ctx, db, "outbound", status, res.Summary, errText(firstErr))
	if okCount == 0 && firstErr != nil {
		return res, firstErr
	}
	return res, nil
}

// pushSubjectNote 将一篇报告推送到 IMA：有映射/同名笔记则追加，否则新建。
func pushSubjectNote(ctx context.Context, db *sql.DB, client ImaSyncer, subject, title, content, folderName string, now time.Time) (string, error) {
	localKey := "subject:" + subject
	var noteID string
	err := db.QueryRowContext(ctx, `SELECT note_id FROM ima_notes WHERE local_key = ?`, localKey).Scan(&noteID)
	if err != nil && err != sql.ErrNoRows {
		return "", fmt.Errorf("读取笔记映射: %w", err)
	}
	if noteID == "" {
		// 本地映射丢失（如换数据目录）时按标题找回原笔记，避免重复新建
		if notes, serr := client.SearchNote(ctx, title); serr == nil {
			for _, n := range notes {
				if n.Title == title {
					noteID = n.NoteID
					break
				}
			}
		}
	}

	var action string
	if noteID != "" {
		if err := client.AppendDoc(ctx, noteID, "\n\n---\n\n"+content); err != nil {
			return "", err
		}
		action = "已追加到笔记"
	} else {
		id, err := client.ImportDoc(ctx, title, content, folderName)
		if err != nil {
			return "", err
		}
		noteID = id
		action = "已新建笔记"
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO ima_notes(local_key, note_id, title, updated_at) VALUES (?,?,?,?)
		ON CONFLICT(local_key) DO UPDATE SET note_id = excluded.note_id, title = excluded.title, updated_at = excluded.updated_at`,
		localKey, noteID, title, now.UnixMilli()); err != nil {
		return "", fmt.Errorf("保存笔记映射: %w", err)
	}
	return action, nil
}

// buildSubjectReport 生成某学科的错题本学习报告（Markdown）。
func buildSubjectReport(ctx context.Context, db *sql.DB, subject string, now time.Time) (string, string, error) {
	var total, due, mastered int
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN status = 'confirmed' AND review_due_at IS NOT NULL AND review_due_at <= ? THEN 1 ELSE 0 END), 0),
		       COALESCE(SUM(CASE WHEN status = 'mastered' THEN 1 ELSE 0 END), 0)
		FROM wrong_questions WHERE subject = ? AND deleted_at IS NULL`,
		now.UnixMilli(), subject).Scan(&total, &due, &mastered); err != nil {
		return "", "", fmt.Errorf("统计错题概况: %w", err)
	}

	weak, err := queryWeakTopics(ctx, db, subject, 8)
	if err != nil {
		return "", "", err
	}

	rows, err := db.QueryContext(ctx, `
		SELECT id, question_type, stem, COALESCE(student_answer,''), COALESCE(correct_answer,''),
		       COALESCE(root_cause,''), COALESCE(error_categories,''), review_stage, status
		FROM wrong_questions
		WHERE subject = ? AND deleted_at IS NULL
		ORDER BY updated_at DESC LIMIT ?`, subject, imaOutboundQuestionLimit)
	if err != nil {
		return "", "", fmt.Errorf("读取错题清单: %w", err)
	}
	type reportQuestion struct {
		id, qType, stem, studentAns, correctAns, rootCause, cats, status string
		stage                                                            int
	}
	var questions []reportQuestion
	for rows.Next() {
		var q reportQuestion
		if err := rows.Scan(&q.id, &q.qType, &q.stem, &q.studentAns, &q.correctAns,
			&q.rootCause, &q.cats, &q.stage, &q.status); err != nil {
			rows.Close()
			return "", "", err
		}
		questions = append(questions, q)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return "", "", err
	}
	rows.Close()

	topicMap, err := questionTopicNameMap(ctx, db, subject, imaOutboundQuestionLimit)
	if err != nil {
		return "", "", err
	}

	subjectName := ai.SubjectName(subject)
	title := fmt.Sprintf("错题本 · %s学习报告", subjectName)
	var b strings.Builder
	fmt.Fprintf(&b, "> 同步时间：%s（由错题本自动生成，每次同步追加一份最新快照）\n\n", now.Format("2006-01-02 15:04"))
	b.WriteString("## 学习概况\n\n")
	fmt.Fprintf(&b, "- 错题总数：%d 道\n- 当前待复习：%d 道\n- 已掌握：%d 道\n", total, due, mastered)
	if len(weak) > 0 {
		b.WriteString("\n## 薄弱知识点（按出错次数排序）\n\n")
		for _, w := range weak {
			fmt.Fprintf(&b, "- %s（%d 题）\n", w.name, w.count)
		}
	}
	if len(questions) > 0 {
		fmt.Fprintf(&b, "\n## 错题清单（最近 %d 道）\n", len(questions))
		for i, q := range questions {
			fmt.Fprintf(&b, "\n### %d. [%s] %s\n\n", i+1, questionTypeLabel(q.qType), truncateRunes(collapseSpaces(q.stem), 100))
			if names := topicMap[q.id]; len(names) > 0 {
				fmt.Fprintf(&b, "- 知识点：%s\n", strings.Join(names, "、"))
			}
			if q.studentAns != "" {
				fmt.Fprintf(&b, "- 我的答案：%s\n", truncateRunes(collapseSpaces(q.studentAns), 80))
			}
			if q.correctAns != "" {
				fmt.Fprintf(&b, "- 正确答案：%s\n", truncateRunes(collapseSpaces(q.correctAns), 80))
			}
			if cats := formatErrorCats(q.cats); cats != "" {
				fmt.Fprintf(&b, "- 错因：%s\n", cats)
			}
			if q.rootCause != "" {
				fmt.Fprintf(&b, "- 根因：%s\n", truncateRunes(collapseSpaces(q.rootCause), 150))
			}
			fmt.Fprintf(&b, "- 复习状态：%s\n", reviewProgressLabel(q.stage, q.status))
		}
	}
	return title, b.String(), nil
}

// topicCount 知识点及错题数（薄弱知识点统计用）。
type topicCount struct {
	name  string
	count int
}

// queryWeakTopics 指定学科出错最多的知识点（按「target」关联统计）。
func queryWeakTopics(ctx context.Context, db *sql.DB, subject string, limit int) ([]topicCount, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT kt.name, COUNT(*) AS c
		FROM question_topics qt
		JOIN kg_topics kt ON kt.topic_id = qt.topic_id
		JOIN wrong_questions wq ON wq.id = qt.question_id
		WHERE wq.subject = ? AND wq.deleted_at IS NULL AND qt.relation = 'target'
		GROUP BY kt.name
		ORDER BY c DESC, kt.name
		LIMIT ?`, subject, limit)
	if err != nil {
		return nil, fmt.Errorf("统计薄弱知识点: %w", err)
	}
	defer rows.Close()
	var out []topicCount
	for rows.Next() {
		var tc topicCount
		if err := rows.Scan(&tc.name, &tc.count); err != nil {
			return nil, err
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}

// questionTopicNameMap 取某学科最近 limit 道错题的关联知识点名称。
func questionTopicNameMap(ctx context.Context, db *sql.DB, subject string, limit int) (map[string][]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT qt.question_id, kt.name
		FROM question_topics qt
		JOIN kg_topics kt ON kt.topic_id = qt.topic_id
		WHERE qt.question_id IN (
			SELECT id FROM wrong_questions WHERE subject = ? AND deleted_at IS NULL
			ORDER BY updated_at DESC LIMIT ?
		)
		ORDER BY qt.question_id, kt.name`, subject, limit)
	if err != nil {
		return nil, fmt.Errorf("读取错题知识点: %w", err)
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var qid, name string
		if err := rows.Scan(&qid, &name); err != nil {
			return nil, err
		}
		out[qid] = append(out[qid], name)
	}
	return out, rows.Err()
}

// listWrongQuestionSubjects 有错题的学科列表。
func listWrongQuestionSubjects(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT DISTINCT subject FROM wrong_questions WHERE deleted_at IS NULL ORDER BY subject`)
	if err != nil {
		return nil, fmt.Errorf("查询错题学科: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SyncInbound 入站同步（IMA → 项目）：按关键词在知识库中搜索资料并缓存到本地 ima_knowledge。
// keywords 为空时自动取错题关联的知识点名称（按出错次数取前若干个）。
func SyncInbound(ctx context.Context, db *sql.DB, client ImaSyncer, kbID string, keywords []string) (*ImaSyncResult, error) {
	if client == nil {
		return nil, fmt.Errorf("IMA 客户端未初始化")
	}
	if strings.TrimSpace(kbID) == "" {
		return nil, fmt.Errorf("未配置资料知识库 ID")
	}
	kws := normalizeImaKeywords(keywords)
	if len(kws) == 0 {
		topics, err := topWrongQuestionTopics(ctx, db, imaInboundKeywordLimit)
		if err != nil {
			return nil, err
		}
		kws = normalizeImaKeywords(topics)
	}
	res := &ImaSyncResult{Direction: "inbound"}
	if len(kws) == 0 {
		res.Summary = "暂无可检索的关键词（先录入错题，或手动指定关键词）"
		logImaSync(ctx, db, "inbound", "success", res.Summary, "")
		return res, nil
	}

	now := time.Now().UnixMilli()
	var updated, failCount int
	var firstErr error
	seen := map[string]bool{}
	mediaFetch := 0
	pdfFetch := 0
	for _, kw := range kws {
		items, err := client.SearchKnowledge(ctx, kbID, kw)
		if err != nil {
			failCount++
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, it := range items {
			if strings.TrimSpace(it.MediaID) == "" {
				continue
			}
			id := imaKnowledgeID(it.MediaID, kw)
			if seen[id] {
				continue
			}
			seen[id] = true
			snippet := truncateRunes(stripHighlightTags(it.HighlightContent), imaKnowledgeSnippetRunes)
			// 平台搜索常不返回高亮片段：按媒体类型补抓正文，截取关键词附近的摘要
			if snippet == "" {
				switch {
				case it.IsTextMedia() && mediaFetch < imaMediaFetchPerSync:
					mediaFetch++
					if text, ferr := client.FetchMediaText(ctx, it.MediaID); ferr == nil {
						snippet = excerptAroundKeyword(text, kw, imaKnowledgeSnippetRunes)
					}
				case it.IsPDF() && pdfFetch < imaPDFFetchPerSync:
					pdfFetch++
					if text, ferr := client.FetchPDFText(ctx, it.MediaID); ferr == nil {
						snippet = excerptAroundKeyword(text, kw, imaKnowledgeSnippetRunes)
					}
				}
			}
			if _, err := db.ExecContext(ctx, `
				INSERT INTO ima_knowledge(id, media_id, title, snippet, knowledge_base_id, keyword, synced_at)
				VALUES (?,?,?,?,?,?,?)
				ON CONFLICT(id) DO UPDATE SET
					title = excluded.title, snippet = excluded.snippet,
					knowledge_base_id = excluded.knowledge_base_id, synced_at = excluded.synced_at`,
				id, it.MediaID, it.Title, snippet, kbID, kw, now); err != nil {
				return nil, fmt.Errorf("保存参考资料: %w", err)
			}
			updated++
		}
	}
	res.Items = updated
	res.Summary = fmt.Sprintf("检索 %d 个关键词，缓存 %d 条参考资料", len(kws), updated)
	status := "success"
	if failCount > 0 {
		status = "failed"
	}
	logImaSync(ctx, db, "inbound", status, res.Summary, errText(firstErr))
	if failCount == len(kws) && firstErr != nil {
		return res, firstErr
	}
	return res, nil
}

// topWrongQuestionTopics 全部错题中出错次数最多的知识点名称。
func topWrongQuestionTopics(ctx context.Context, db *sql.DB, limit int) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT kt.name, COUNT(*) AS c
		FROM question_topics qt
		JOIN kg_topics kt ON kt.topic_id = qt.topic_id
		JOIN wrong_questions wq ON wq.id = qt.question_id
		WHERE wq.deleted_at IS NULL AND qt.relation = 'target'
		GROUP BY kt.name
		ORDER BY c DESC, kt.name
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询高频错题知识点: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name string
		var c int
		if err := rows.Scan(&name, &c); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// BuildKnowledgeReference 按知识点关键词从本地缓存的 IMA 资料中检索片段，供答疑/诊断引用。
// 无命中或查询失败返回空字符串（调用方降级为不注入）。
func BuildKnowledgeReference(ctx context.Context, db *sql.DB, keywords []string) string {
	if db == nil {
		return ""
	}
	kws := normalizeImaKeywords(keywords)
	if len(kws) == 0 {
		return ""
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(kws)), ",")
	args := make([]any, 0, len(kws)+1)
	for _, k := range kws {
		args = append(args, k)
	}
	args = append(args, knowledgeRefMaxItems)
	rows, err := db.QueryContext(ctx, `
		SELECT title, snippet FROM ima_knowledge
		WHERE keyword IN (`+placeholders+`)
		ORDER BY synced_at DESC LIMIT ?`, args...)
	if err != nil {
		return ""
	}
	defer rows.Close()

	var b strings.Builder
	seen := map[string]bool{}
	for rows.Next() {
		var title, snippet string
		if err := rows.Scan(&title, &snippet); err != nil {
			break
		}
		if title == "" || seen[title] {
			continue
		}
		seen[title] = true
		line := "- 《" + title + "》"
		if snippet != "" {
			line += "：" + truncateRunes(snippet, knowledgeRefSnippetRunes)
		}
		if b.Len()+len(line) > knowledgeRefMaxRunes {
			break
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// ListImaSyncLogs 最近的同步历史（新→旧）。
func ListImaSyncLogs(ctx context.Context, db *sql.DB, limit int) ([]ImaSyncLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, direction, status, summary, error, created_at
		FROM ima_sync_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询同步历史: %w", err)
	}
	defer rows.Close()
	out := make([]ImaSyncLog, 0)
	for rows.Next() {
		var l ImaSyncLog
		if err := rows.Scan(&l.ID, &l.Direction, &l.Status, &l.Summary, &l.Error, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ListImaKnowledge 本地缓存的参考资料（新→旧）。
func ListImaKnowledge(ctx context.Context, db *sql.DB, limit int) ([]ImaKnowledgeItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, media_id, title, snippet, keyword, synced_at
		FROM ima_knowledge ORDER BY synced_at DESC, id LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询参考资料: %w", err)
	}
	defer rows.Close()
	out := make([]ImaKnowledgeItem, 0)
	for rows.Next() {
		var it ImaKnowledgeItem
		if err := rows.Scan(&it.ID, &it.MediaID, &it.Title, &it.Snippet, &it.Keyword, &it.SyncedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// CountImaKnowledge 本地参考资料总数。
func CountImaKnowledge(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM ima_knowledge`).Scan(&n); err != nil {
		return 0, fmt.Errorf("统计参考资料: %w", err)
	}
	return n, nil
}

// logImaSync 写同步日志（失败不影响主流程）。
func logImaSync(ctx context.Context, db *sql.DB, direction, status, summary, errMsg string) {
	if db == nil {
		return
	}
	_, _ = db.ExecContext(ctx, `
		INSERT INTO ima_sync_logs(direction, status, summary, error, created_at) VALUES (?,?,?,?,?)`,
		direction, status, summary, errMsg, time.Now().UnixMilli())
}

// imaKnowledgeID 生成参考资料主键（同一 media 被多个关键词命中时各自缓存一条）。
func imaKnowledgeID(mediaID, keyword string) string {
	sum := sha1.Sum([]byte(mediaID + "|" + keyword))
	return "imak_" + hex.EncodeToString(sum[:8])
}

// normalizeImaKeywords 清理关键词：去空白、去重、截断长度、限制数量。
func normalizeImaKeywords(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, k := range in {
		k = strings.TrimSpace(collapseSpaces(k))
		if k == "" {
			continue
		}
		k = truncateRunes(k, 40)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
		if len(out) >= imaInboundMaxKeywords {
			break
		}
	}
	return out
}

// stripHighlightTags 去掉搜索高亮标签（<em>…</em>）。
func stripHighlightTags(s string) string {
	r := strings.NewReplacer("<em>", "", "</em>", "", "<EM>", "", "</EM>", "")
	return strings.TrimSpace(r.Replace(s))
}

// excerptAroundKeyword 从资料正文中截取关键词附近的片段作为摘要；
// 未命中关键词时取开头 maxRunes 字。结果会折叠空白并加省略号。
func excerptAroundKeyword(content, keyword string, maxRunes int) string {
	text := collapseSpaces(content)
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	start := 0
	if kw := []rune(strings.TrimSpace(keyword)); len(kw) > 0 {
		lower := []rune(strings.ToLower(text))
		lowerKW := []rune(strings.ToLower(string(kw)))
		for i := 0; i+len(lowerKW) <= len(lower); i++ {
			if string(lower[i:i+len(lowerKW)]) == string(lowerKW) {
				start = i - maxRunes/3
				if start < 0 {
					start = 0
				}
				break
			}
		}
	}
	end := start + maxRunes
	if end > len(runes) {
		end = len(runes)
		start = end - maxRunes
		if start < 0 {
			start = 0
		}
	}
	out := string(runes[start:end])
	if start > 0 {
		out = "…" + out
	}
	if end < len(runes) {
		out += "…"
	}
	return out
}

// collapseSpaces 把换行/连续空白折叠为单个空格（避免破坏 Markdown 列表结构）。
func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// formatErrorCats 把 error_categories JSON 数组格式化为「计算失误、审题不清」。
func formatErrorCats(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" || raw == "[]" {
		return ""
	}
	var cats []string
	if err := json.Unmarshal([]byte(raw), &cats); err != nil {
		return raw
	}
	return strings.Join(cats, "、")
}

// reviewProgressLabel 复习状态中文描述。
func reviewProgressLabel(stage int, status string) string {
	if status == "mastered" {
		return "已掌握"
	}
	return fmt.Sprintf("复习中（第 %d 轮）", stage+1)
}
