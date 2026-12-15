package kg

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Topic 内存中的知识点节点。
type Topic struct {
	TopicID         string        `json:"topic_id"`
	Subject         string        `json:"subject"`
	Name            string        `json:"name"`
	Domain          string        `json:"domain"`
	Grade           int           `json:"grade"`
	Semester        string        `json:"semester"`
	Chapter         string        `json:"chapter"`
	TopicType       string        `json:"topic_type"`
	Description     string        `json:"description"`
	MasteryCriteria []string      `json:"mastery_criteria,omitempty"`
	Standards       []StandardRef `json:"standards,omitempty"`
	RootReason      string        `json:"root_reason,omitempty"`
	IsCustom        bool          `json:"is_custom"`
}

// StandardRef 节点关联的课标引用。
type StandardRef struct {
	ID         string `json:"id"`
	Confidence string `json:"confidence"`
}

// Edge 先修边。
type Edge struct {
	TopicID        string `json:"topic_id"`
	PrerequisiteID string `json:"prerequisite_id"`
	Strength       string `json:"strength"` // hard | soft
	Reason         string `json:"reason"`
}

// Engine 知识图谱内存引擎：启动时全量加载，读多写少。
type Engine struct {
	mu         sync.RWMutex
	db         *sql.DB
	topics     map[string]*Topic
	prereqs    map[string][]Edge // topic → 其先修边（指向更基础的知识点）
	dependents map[string][]Edge // topic → 依赖它的边（它是谁的前置）
	byName     map[string]string // name → topic_id（首个命中，重名取年级最低）
	loaded     bool
}

// NewEngine 创建空引擎。
func NewEngine(db *sql.DB) *Engine {
	return &Engine{db: db}
}

// Load 从数据库全量加载图谱（导入完成后调用）。
func (e *Engine) Load(ctx context.Context) error {
	topics := make(map[string]*Topic)
	rows, err := e.db.QueryContext(ctx, `
		SELECT topic_id, subject, name, domain, grade, semester, chapter, topic_type, description, mastery_criteria, standards, root_reason, is_custom
		FROM kg_topics`)
	if err != nil {
		return fmt.Errorf("加载节点: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var t Topic
		var mc, stdRefs, domain, semester, chapter, ttype, desc, rootReason sql.NullString
		var isCustom int
		if err := rows.Scan(&t.TopicID, &t.Subject, &t.Name, &domain, &t.Grade, &semester,
			&chapter, &ttype, &desc, &mc, &stdRefs, &rootReason, &isCustom); err != nil {
			return fmt.Errorf("扫描节点: %w", err)
		}
		t.Domain, t.Semester, t.Chapter, t.TopicType = domain.String, semester.String, chapter.String, ttype.String
		t.Description, t.RootReason = desc.String, rootReason.String
		t.IsCustom = isCustom == 1
		if mc.Valid {
			_ = json.Unmarshal([]byte(mc.String), &t.MasteryCriteria)
		}
		if stdRefs.Valid {
			_ = json.Unmarshal([]byte(stdRefs.String), &t.Standards)
		}
		topics[t.TopicID] = &t
	}
	if err := rows.Err(); err != nil {
		return err
	}

	prereqs := make(map[string][]Edge)
	dependents := make(map[string][]Edge)
	drows, err := e.db.QueryContext(ctx, `SELECT topic_id, prerequisite_id, strength, reason FROM kg_dependencies`)
	if err != nil {
		return fmt.Errorf("加载边: %w", err)
	}
	defer drows.Close()
	for drows.Next() {
		var e2 Edge
		var reason sql.NullString
		if err := drows.Scan(&e2.TopicID, &e2.PrerequisiteID, &e2.Strength, &reason); err != nil {
			return err
		}
		e2.Reason = reason.String
		if _, ok := topics[e2.TopicID]; !ok {
			continue // 悬空边防御
		}
		if _, ok := topics[e2.PrerequisiteID]; !ok {
			continue
		}
		prereqs[e2.TopicID] = append(prereqs[e2.TopicID], e2)
		dependents[e2.PrerequisiteID] = append(dependents[e2.PrerequisiteID], e2)
	}
	if err := drows.Err(); err != nil {
		return err
	}

	byName := make(map[string]string, len(topics))
	for id, t := range topics {
		if _, dup := byName[t.Name]; !dup {
			byName[t.Name] = id
		}
	}

	e.mu.Lock()
	e.topics, e.prereqs, e.dependents, e.byName = topics, prereqs, dependents, byName
	e.loaded = true
	e.mu.Unlock()
	return nil
}

// Loaded 是否已加载。
func (e *Engine) Loaded() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.loaded
}

// Count 返回已加载节点数。
func (e *Engine) Count() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.topics)
}

// Get 按 id 查节点。
func (e *Engine) Get(id string) (*Topic, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	t, ok := e.topics[id]
	return t, ok
}

// ResolveName 名称 → id（找不到返回原名称，兼容自定义知识点）。
func (e *Engine) ResolveName(name string) string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if id, ok := e.byName[name]; ok {
		return id
	}
	return name
}

// FuzzyMatchNames 模糊匹配候选：名称双向包含（节点名含 name 或 name 含节点名），
// 可选按学科/年级过滤，返回候选 id（按名称长度降序，越接近越靠前）。
// 用于归因数据是宽泛名称（如「应用题」「一元一次方程」）时兜底连接图谱。
func (e *Engine) FuzzyMatchNames(name, subject string, grade int, limit int) []string {
	name = strings.TrimSpace(name)
	if len(name) < 2 {
		return nil
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	type cand struct {
		id   string
		nlen int
	}
	var out []cand
	for id, t := range e.topics {
		if subject != "" && t.Subject != subject {
			continue
		}
		if grade > 0 && t.Grade > 0 && t.Grade != grade {
			continue
		}
		if strings.Contains(t.Name, name) || strings.Contains(name, t.Name) {
			out = append(out, cand{id, len([]rune(t.Name))})
		}
	}
	// 名称越长越具体，优先
	sort.Slice(out, func(i, j int) bool { return out[i].nlen > out[j].nlen })
	ids := make([]string, 0, len(out))
	for i, c := range out {
		if limit > 0 && i >= limit {
			break
		}
		ids = append(ids, c.id)
	}
	return ids
}

// ResolveNamesBest 多名称联合解析：AI 诊断常给一组宽泛名称
// （如「应用题」「一元一次方程」「列方程解应用题」），图谱里无精确同名节点。
// 联合投票：一个图谱节点同时覆盖多个名称者优先（更可能是真正的考点），
// 单个名称内再按与节点名的最长公共子串接近度选择；全失败的名称保留原样。
// 返回与 names 一一对应的解析结果（图谱 id 或原名称）。
func (e *Engine) ResolveNamesBest(names []string, subject string) []string {
	if len(names) == 0 {
		return names
	}
	e.mu.RLock()
	defer e.mu.RUnlock()

	// 每名称候选集：精确 + 双向子串 + 最长公共子串（≥4 字连续）
	candSets := make([]map[string]bool, len(names))
	for i, name := range names {
		set := map[string]bool{}
		if id, ok := e.byName[name]; ok {
			set[id] = true
		}
		for id, t := range e.topics {
			if subject != "" && t.Subject != subject {
				continue
			}
			if strings.Contains(t.Name, name) || strings.Contains(name, t.Name) {
				set[id] = true
				continue
			}
			if lcsLength(name, t.Name) >= 4 {
				set[id] = true
			}
		}
		candSets[i] = set
	}

	// 全局票表：节点被几个名称覆盖
	votes := map[string]int{}
	for _, set := range candSets {
		for id := range set {
			votes[id]++
		}
	}

	out := make([]string, len(names))
	for i, name := range names {
		if len(candSets[i]) == 0 {
			out[i] = name // 无法解析，保留原名称
			continue
		}
		// 确定性选择：票数（被几个名称覆盖）→ LCS 接近度 → 节点名长度（更具体）→ id
		ids := make([]string, 0, len(candSets[i]))
		for id := range candSets[i] {
			ids = append(ids, id)
		}
		lcsOf := map[string]int{}
		for _, id := range ids {
			lcsOf[id] = lcsLength(name, e.topics[id].Name)
		}
		sort.Slice(ids, func(a, b int) bool {
			ida, idb := ids[a], ids[b]
			if votes[ida] != votes[idb] {
				return votes[ida] > votes[idb]
			}
			if lcsOf[ida] != lcsOf[idb] {
				return lcsOf[ida] > lcsOf[idb]
			}
			na, nb := len([]rune(e.topics[ida].Name)), len([]rune(e.topics[idb].Name))
			if na != nb {
				return na > nb
			}
			return ida < idb
		})
		out[i] = ids[0]
	}
	return out
}

// InferGrade 由知识点名称联合推断年级：先按 ResolveNamesBest 的联合解析
// 把名称映射到图谱节点，再对命中节点的年级做众数聚合，平局取较高年级
// （综合题往往跨年级考查，归高年级更合理）。全部名称未命中时返回 false，
// 调用方应保持原有年级判断。
func (e *Engine) InferGrade(names []string, subject string) (int, bool) {
	if len(names) == 0 {
		return 0, false
	}
	resolved := e.ResolveNamesBest(names, subject)

	e.mu.RLock()
	defer e.mu.RUnlock()
	counts := make(map[int]int, len(resolved))
	for _, id := range resolved {
		t, ok := e.topics[id]
		if !ok || t.Grade <= 0 {
			continue // 未解析的名称保留原样，不参与投票
		}
		if subject != "" && t.Subject != subject {
			continue // 严格学科隔离：精确命中其他学科同名节点不参与投票
		}
		counts[t.Grade]++
	}
	if len(counts) == 0 {
		return 0, false
	}
	best, bestCount := 0, 0
	for g, c := range counts {
		if c > bestCount || (c == bestCount && g > best) {
			best, bestCount = g, c
		}
	}
	return best, true
}

// lcsLength 最长公共连续子串长度（按 rune）。
func lcsLength(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return 0
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	max := 0
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			if ra[i-1] == rb[j-1] {
				cur[j] = prev[j-1] + 1
				if cur[j] > max {
					max = cur[j]
				}
			} else {
				cur[j] = 0
			}
		}
		prev, cur = cur, prev
	}
	return max
}

// Search 分页搜索：学科/年级/关键词（名称、chapter、description 模糊）。
func (e *Engine) Search(subject string, grade int, keyword string, offset, limit int) ([]*Topic, int) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	var matched []*Topic
	kw := strings.ToLower(strings.TrimSpace(keyword))
	for _, t := range e.topics {
		if subject != "" && t.Subject != subject {
			continue
		}
		if grade > 0 && t.Grade != grade {
			continue
		}
		if kw != "" {
			hay := strings.ToLower(t.Name + " " + t.Chapter + " " + t.Description + " " + t.Domain)
			if !strings.Contains(hay, kw) {
				continue
			}
		}
		matched = append(matched, t)
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].Grade != matched[j].Grade {
			return matched[i].Grade < matched[j].Grade
		}
		return matched[i].Name < matched[j].Name
	})
	total := len(matched)
	if offset > total {
		offset = total
	}
	if offset+limit > total {
		limit = total - offset
	}
	if limit < 0 {
		limit = 0
	}
	return matched[offset : offset+limit], total
}

// PrereqsOf 返回节点的先修边。
func (e *Engine) PrereqsOf(id string) []Edge {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return prereqsCopy(e.prereqs[id])
}

// DependentsOf 返回依赖该节点的边。
func (e *Engine) DependentsOf(id string) []Edge {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return prereqsCopy(e.dependents[id])
}

func prereqsCopy(in []Edge) []Edge {
	if len(in) == 0 {
		return nil
	}
	out := make([]Edge, len(in))
	copy(out, in)
	return out
}

// ---- 先修回溯算法 ----

// BacktrackOptions 回溯参数。
type BacktrackOptions struct {
	MaxDepth    int            // 最大深度，默认 3（0 → 3）
	WrongCounts map[string]int // topic_id → 用户在该知识点的错题数（加权）
}

// PathNode 回溯路径节点。
type PathNode struct {
	TopicID string `json:"topic_id"`
	Name    string `json:"name"`
}

// RootCause 根因分析结果。
type RootCause struct {
	TopicID    string     `json:"topic_id"`
	Name       string     `json:"name"`
	Depth      int        `json:"depth"`  // 距目标几步
	Weight     float64    `json:"weight"` // 1.0 + 错题数*0.2
	WrongCount int        `json:"wrong_count"`
	Path       []PathNode `json:"path"` // 从目标节点到根因的路径
}

// Backtrack 从目标知识点沿 hard 边向上回溯，返回按权重排序的根因候选。
// BFS 保证每个先修点取最短深度，parent 链重建路径。
func (e *Engine) Backtrack(topicIDs []string, opt BacktrackOptions) []RootCause {
	if opt.MaxDepth <= 0 {
		opt.MaxDepth = 3
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if !e.loaded {
		return nil
	}

	type reached struct {
		depth  int
		parent string
	}
	best := make(map[string]*reached)
	queue := []string{}
	for _, id := range topicIDs {
		if _, ok := e.topics[id]; ok {
			if _, dup := best[id]; !dup {
				best[id] = &reached{depth: 0, parent: ""}
				queue = append(queue, id)
			}
		}
	}

	for i := 0; i < len(queue); i++ {
		cur := queue[i]
		rc := best[cur]
		if rc.depth >= opt.MaxDepth {
			continue
		}
		for _, edge := range e.prereqs[cur] {
			if edge.Strength != "hard" {
				continue
			}
			if _, visited := best[edge.PrerequisiteID]; visited {
				continue
			}
			best[edge.PrerequisiteID] = &reached{depth: rc.depth + 1, parent: cur}
			queue = append(queue, edge.PrerequisiteID)
		}
	}

	roots := make([]RootCause, 0, len(best))
	for id, rc := range best {
		if rc.depth == 0 {
			continue // 目标节点自身不是根因
		}
		t := e.topics[id]
		wrong := opt.WrongCounts[id]
		// 路径重建：从 id 沿 parent 回到某个起点
		path := []PathNode{{TopicID: id, Name: t.Name}}
		for cur := id; best[cur].parent != ""; {
			p := best[cur].parent
			path = append(path, PathNode{TopicID: p, Name: e.topics[p].Name})
			cur = p
		}
		// 反转：从起点 → 根因
		for l, r := 0, len(path)-1; l < r; l, r = l+1, r-1 {
			path[l], path[r] = path[r], path[l]
		}
		roots = append(roots, RootCause{
			TopicID:    id,
			Name:       t.Name,
			Depth:      rc.depth,
			Weight:     1.0 + float64(wrong)*0.2,
			WrongCount: wrong,
			Path:       path,
		})
	}

	sort.Slice(roots, func(i, j int) bool {
		if roots[i].Weight != roots[j].Weight {
			return roots[i].Weight > roots[j].Weight
		}
		if roots[i].Depth != roots[j].Depth {
			return roots[i].Depth < roots[j].Depth
		}
		return roots[i].Name < roots[j].Name
	})
	return roots
}
