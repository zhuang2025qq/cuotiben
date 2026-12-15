# 03 · 知识图谱方案

本文档定义错题本应用的知识图谱来源、数据模型映射、导入流程、归因算法与学科扩展方案。

## 1. 数据来源

### 1.1 选定项目

**`cn-math-taxonomy`**（https://github.com/xuxiong/cn-math-taxonomy）

- 在线演示：https://xuxiong.github.io/cn-math-taxonomy/
- 数据格式参考 Marble `os-taxonomy`（topics + dependencies，裸 JSON 数组）
- 课标对齐、人教版教材、含先修关系与题库
- 覆盖学科：数学、英语、物理、化学、语文、生物、地理、历史、科学、道法

### 1.2 选择理由

| 维度 | cn-math-taxonomy | 评价 |
| --- | --- | --- |
| 课标对齐 | 对齐 2022 版义教课标 + 2017 版高中课标 | ✅ 权威 |
| 先修关系 | hard/soft 双强度边，已做传递约简 | ✅ 可回溯根因 |
| 题库 | 各学科自带诊断题（每点 4 题） | ✅ 可作为出题参考 |
| 数据格式 | 纯 JSON，无外部依赖 | ✅ 易导入 |
| 学科覆盖 | 10 学科，数学最完整（870 点 / 3627 题） | ✅ 满足扩展需求 |
| 许可证 | CC BY-NC 4.0 | ⚠️ 个人/教学免费，商用需授权 |

### 1.3 许可证合规

- **本项目定位**：个人学习 / 教学用途（非商业）→ 可直接使用并署名；
- **署名要求**：在"关于"页与备份导出文件中注明数据来源 `cn-math-taxonomy (CC BY-NC 4.0)`；
- **修改声明**：若对数据做修改，需在导出时标注"基于 cn-math-taxonomy 修改"；
- **商用红线**：若未来转为付费产品，必须先取得上游商用授权（联系方式见上游 README）。

## 2. 数据结构映射

### 2.1 原始数据文件

| 文件 | 内容 | 规模（数学） |
| --- | --- | --- |
| `data/topics.json` | 知识点节点（JSON 数组） | 870 |
| `data/dependencies.json` | 先修边（JSON 数组） | 1459 |
| `data/questions.json` | 题库（每点 4 题） | 3627 |
| `data/cn-curriculum-standards.json` | 课标条目 | 314 |
| `data/id-aliases.json` | 旧 id 兼容映射 | — |
| `data/mappings/*.json` | 教材版本对照（沪教/苏教等） | 可选 |

### 2.2 topics.json 字段映射

| 原始字段 | 本应用字段 | 说明 |
| --- | --- | --- |
| `id` | `topic_id`（主键） | 如 `cnm_221` |
| `name` | `name` | 中文名 |
| `domain` | `domain` | 数与代数/图形与几何/统计与概率/综合与实践 |
| `grade` | `grade` | 1–9 / 10–14（高中） |
| `semester` | `semester` | 上/下/全 |
| `chapter` | `chapter` | 人教版章节 |
| `type` | `topic_type` | conceptual/procedural/reasoning/application/modeling |
| `description` | `description` | 通俗说明 |
| `mastery_criteria` | `mastery_criteria`（JSON 数组） | 掌握标准 |
| `diagnostic_question` | `diagnostic_question`（JSON） | 兼容保留，实际题目在 questions.json |
| `external` | `is_external` | 全为 false |
| `standards` | `standards`（JSON 数组） | 课标映射 |
| `root_reason` | `root_reason` | 根节点说明 |
| `mappings` | `edition_mappings`（JSON） | 教材版本对照 |
| `mathLinks` | `math_links`（JSON 数组） | 跨学科数学链接（物理用） |
| —（由 id 前缀推断） | `subject` | math/english/physics/... |

### 2.3 dependencies.json 字段映射

| 原始字段 | 本应用字段 | 说明 |
| --- | --- | --- |
| `topicId` | `topic_id`（外键） | 依赖方 |
| `prerequisiteId` | `prerequisite_id`（外键） | 被依赖方（先修） |
| `strength` | `strength` | hard / soft |
| `reason` | `reason` | 中文理由 |

语义：`topic_id` 学之前需先学 `prerequisite_id`。

### 2.4 questions.json 字段映射

| 原始字段 | 本应用字段 | 说明 |
| --- | --- | --- |
| `id`（如 `cnm_221_q1`） | `question_id`（主键） | |
| —（由 id 解析） | `topic_id`（外键） | 去掉 `_qN` 后缀 |
| `type` | `question_type` | numeric/choice/short/self |
| `difficulty` | `difficulty` | basic/standard/advanced/challenge |
| `question` | `stem` | 题干 |
| `answer` | `answer` | 答案（选择题为正确选项文字） |
| `verify` | `verify_expr` | 自动核验表达式（可选） |
| `options` | `options`（JSON） | 选择题选项 |
| `figure` | `figure_svg` | 内联 SVG 配图（可选） |
| `percent` | `is_percent` | 物理效率题标识 |

### 2.5 id 命名规则（学科识别）

| 学科 | 小学 | 初中 | 高中 |
| --- | --- | --- | --- |
| 数学 | `cnm_pNNN` | `cnm_NNN` | `cnm_hNNN` |
| 英语 | `cne_pNNN` | `cne_jNNN` | `cne_hNNN` |
| 物理 | — | `cnp_NNN` | `cnp_hNNN` |
| 语文 | `cnc_pNNN` | `cnc_jNNN` | — |
| 化学 | — | `cnk_jNNN` | — |
| 生物 | — | `cnb_jNNN` | — |
| 历史 | — | `cnh_jNNN` | — |
| 地理 | — | `cng_jNNN` | — |
| 科学 | `cns_pNNN` | — | — |
| 道法 | `cnd_pNNN` | — | — |

应用通过 id 前缀自动识别学科，无需额外学科字段。

## 3. 导入流程

### 3.1 内置数据策略

- 首次启动：从应用内置资源（embedded assets）解压数学数据到用户数据目录 `~/.cuotiben/kg/math/`；
- 内置数据带版本号（取自上游 commit 或 release tag）；
- 用户可在设置中"检查更新"（对比本地版本与上游 release）。

### 3.2 手动导入/更新流程

```
用户选择 JSON 文件（或目录）
   ↓
解析 + 校验（id 唯一、边两端存在、无环、必填字段齐全）
   ↓
Diff 计算：新增 N 节点 / 更新 M 节点 / 删除 K 节点
   ↓
展示预览（按学科分组统计）
   ↓
用户确认
   ↓
事务写入（先 topics，再 standards，再 dependencies，最后 questions）
   ↓
重建图谱索引（邻接表 + 反向邻接表）
   ↓
记录导入版本，写入 kg_imports 表
```

### 3.3 校验规则（沿用上游 `validate.py`）

- JSON 合法；
- id 全局唯一；
- 必填字段齐全（`id`/`name`/`domain`/`grade`）；
- dependencies 两端 id 都存在于 topics；
- 无自环、无重复边、无环；
- 每个非外部知识点要么有先修边，要么有 `root_reason`；
- 不允许跨学科先修边（物理→数学的链接走 `math_links`，不进 dependencies）。

### 3.4 升级与保留策略

- 官方数据升级时：覆盖官方节点与边，**保留用户自定义节点与边**；
- 自定义节点 id 前缀强制为 `custom_`，避免与官方 id 冲突；
- 用户对官方节点的修改（如改了 name）默认被升级覆盖，但可在导入预览时勾选"保留本地修改"。

## 4. 归因算法

### 4.1 错题→知识点匹配

AI 在提取阶段输出 `candidate_topics`（候选知识点 id 列表）。匹配策略：

1. **强匹配**：AI 输出的 id 在已导入图谱中存在 → 直接关联；
2. **弱匹配**：AI 输出的知识点名称（非 id）→ 模糊匹配图谱 `name` 字段 → 用户确认；
3. **无匹配**：AI 无法定位 → 用户从图谱手动选择，或标记为"未归类"。

### 4.2 先修回溯（根因定位）

对错题关联的目标知识点 `T`：

```
function backtrack(T, depth=3):
    roots = []
    queue = [(T, 0)]
    visited = {T}
    while queue:
        node, d = queue.pop()
        if d >= depth: continue
        for edge in dependencies where topic_id == node and strength == "hard":
            prereq = edge.prerequisite_id
            if prereq not in visited:
                visited.add(prereq)
                # 若该先修点在用户历史错题中出现 → 提升根因置信度
                weight = 1.0 + (count_user_errors(prereq) * 0.2)
                roots.append({topic: prereq, depth: d+1, weight, path: ...})
                queue.append((prereq, d+1))
    return sort(roots, by weight desc, depth asc)
```

输出：根因知识点列表（按置信度排序）+ 每个根因到目标的先修路径。

### 4.3 软边的用途

`soft` 边不参与根因回溯（避免噪声），但用于：
- "相关知识点"推荐（图谱浏览时展示）；
- 复习路径扩展（"学完这个，顺便复习那个会更有帮助"）。

### 4.4 跨学科链接

物理知识点的 `math_links` 指向数学知识点：
- 仅在物理错题详情页展示"用到的数学知识点"；
- 不进入回溯链（避免物理错题回溯到小学数学造成噪声）；
- 若用户同时有数学错题本，可在设置中开启"跨学科联动"（V2）。

## 5. 学科扩展方案

### 5.1 扩展步骤

```
新增学科 X
   ↓
导入 topics.json（subject=X）→ 自动建节点
   ↓
导入 dependencies.json（仅 X 内部边）
   ↓
导入 questions.json（X 的题目）
   ↓
前端学科切换器启用 X
   ↓
AI 提取/归因提示词加入 X 的学科上下文
```

### 5.2 MVP → V2 扩展计划

| 学科 | 数据就绪 | 计划版本 | 备注 |
| --- | --- | --- | --- |
| 数学 | ✅ 已上线 | MVP | 870 知识点（cnm_ 前缀，math-v1.1） |
| 英语 | ✅ 已上线 | MVP | 自建 120 知识点（cne_ 前缀，english-v1.1）：语音/词汇/语法/话题四领域，小学按课本主题单元组织（三上~六下），初中语法主线 |
| 物理 | ✅ | V2 | 269 知识点，含 math_links |
| 化学 | ✅ | V2 | 45 知识点（初中） |
| 语文 | ✅ | V3 | 682 知识点，归因以"知识点"为主 |
| 生物/地理/历史 | ✅ | V3 | 视用户反馈优先级 |

**英语学科落地要点**（已实现）：
- 学科切换：图谱浏览/诊断/拍照录入三处均有学科选择器，年级范围英语 3–9、数学 1–14；
- 领域顺序：语音 → 词汇 → 语法 → 话题与功能（`domainOrder` 适配）；
- 课标：义务教育英语课程标准（2022 年版），id 前缀 `ces-2022`；
- 提取/生成提示词学科适配：语言学科无 LaTeX 公式要求，题干保持原文；
- 主题单元（如「My school things」「Shopping」）直接作为 chapter，与课本单元对齐。

### 5.3 学科差异处理

- **数学/物理/化学**：题干含公式 → 必须支持 LaTeX 渲染与 AI 公式识别；
- **英语**：无公式，但需支持听力/口语题外的题型 → MVP 不出听口题；
- **语文**：题干以长文本为主 → AI 提示词需调整，归因粒度更粗；
- **物理**：题干含单位 → AI 提取时保留单位，数值题判分支持单位识别（参考上游单位列表）。

## 6. 数据版本与同步

### 6.1 版本记录

- `kg_imports` 表记录每次导入：来源（内置/用户文件）、版本号、时间、节点/边数量、校验哈希；
- 知识图谱数据目录结构：
  ```
  ~/.cuotiben/kg/
    math/
      topics.json
      dependencies.json
      questions.json
      standards.json
      meta.json          # 版本号、来源、导入时间
    english/
      ...
    physics/
      ...
  ```

### 6.2 备份中的知识图谱

- 备份包内含知识图谱快照（与错题关联的版本）；
- 恢复时优先用备份中的图谱，确保错题关联不失效；
- 恢复后提示用户"是否检查图谱更新"。

## 7. 风险与对策

| 风险 | 概率 | 对策 |
| --- | --- | --- |
| 图谱数据质量（AI 生成未全审） | 中 | 归因结果可人工修正；导入时校验 + 抽检流程 |
| 版本升级覆盖用户自定义 | 低 | `is_custom` 节点升级不覆盖；导入预览可勾选保留本地修改 |
| 图谱与错题关联悬空（删点） | 低 | 删除知识点前检查错题关联，有关联则提示转 custom 保留 |
| 跨体系数据混杂 | 中 | §8 体系维度隔离；namespace 前缀强制检测 |

## 8. 外部知识图谱体系导入规划（学而思等，P4）

> 状态：**规划稿，未开发**。目标：支持导入第三方培优体系（学而思、举一反三等），
> 与课标体系**共存、可切换、可映射**。

### 8.1 现状与缺口

| 项 | 现状 | 缺口 |
| --- | --- | --- |
| 体系维度 | 无——课标数学/英语靠 `subject` + id 前缀（cnm_/cne_）隐式区分 | 学而思数学与课标数学同为 `subject=math`，节点会混在一起，无法分视图 |
| 导入接口 | `POST /kg/import` 仅内置数据重导入 | 无外部 JSON/zip 上传导入 |
| 跨体系 | 无 | 无知识点对齐机制 |

### 8.2 体系（Taxonomy）模型

新增 `kg_taxonomies` 体系注册表：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `id` | TEXT PK | 如 `cn-math` / `xes-math` |
| `name` | TEXT | 显示名（课标数学 / 学而思数学） |
| `subject` | TEXT | math / english |
| `namespace` | TEXT | 知识点 id 前缀（`cnm_` / `xes_`） |
| `version` | TEXT | 体系数据版本 |
| `status` | TEXT | active / disabled |
| `is_builtin` | INTEGER | 内置体系（课标）不可删 |
| `description` / `source_url` / `license` | TEXT | 数据来源与授权说明 |

`kg_topics` 等四表**加 `taxonomy_id` 列**（迁移）：存量数据回填 `cn-math` / `cn-english`。

体系 = 一级视图维度：图谱浏览、归因候选、诊断、薄弱看板、训练出题全部按当前激活体系过滤。

### 8.3 id namespace 规则

| 体系 | 前缀 | 示例 |
| --- | --- | --- |
| 课标数学 | `cnm_` | cnm_045 |
| 课标英语 | `cne_` | cne_g05 |
| 学而思数学 | `xes_` | xes_calc_01（计算模块） |
| 用户自定义 | `custom_` | custom_abc |

导入校验时做**前缀冲突检测**（同一前缀只允许注册一个体系）。

### 8.4 外部导入格式（与内置四件套一致）

```
xes-math-v1.zip
  ├─ taxonomy.json        # meta：id/name/subject/namespace/version/license
  ├─ topics.json          # 节点（含 domain/grade/chapter）
  ├─ dependencies.json    # 体系内部先修边
  ├─ questions.json       # 题库（可选）
  └─ standards.json       # 课标（培优体系通常无，可选）
```

**数据获取途径**（学而思体系为例）：
1. **AI 辅助生成**（推荐）：仿英语数据集流程写 `gen_xes_math.py`——学而思数学七大模块（计算/几何/应用题/计数/数论/组合/行程）× 12 级体系结构化生成，人工抽检后打包；
2. 人工整理课程大纲 → 结构化 JSON；
3. 用户间 zip 共享（社区分发）。

### 8.5 导入流程（扩展 §3.2）

```
上传 zip/JSON
   ↓
schema 校验（§3.3 规则）+ namespace 冲突检测
   ↓
Diff 预览：新体系 → 新增 N 节点 / M 边 / K 题；
          已有体系升级 → 新增/更新/删除统计
   ↓
用户确认
   ↓
事务写入（kg_taxonomies + 四表 + kg_imports 记录）
   ↓
重建索引 → 前端体系切换器出现新体系
```

### 8.6 跨体系映射（增强，可选）

`kg_topic_mappings` 表：`from_id` / `to_id` / `type`（equivalent / broader / narrower）/ `confidence` / `source`（auto / manual）。

**核心价值场景**：错题归因到课标「分数应用题」→ 映射学而思「分数应用题专题」→ **训练时用培优题**（课标归因 + 培优训练两不误）。

映射构建：AI 辅助对齐（名称/描述相似度 + LLM 判断）→ 人工确认页。

### 8.7 分阶段计划

| 阶段 | 内容 | 估时 | 依赖 |
| --- | --- | --- | --- |
| **P4-A 导入框架** | kg_taxonomies 表 + taxonomy_id 迁移 + 外部 zip 导入接口（校验/Diff/事务）+ 体系管理页（列表/启用/禁用/删除） | ~2 天 | 无 |
| **P4-B 体系共存** | 前端体系切换器（图谱/诊断/看板/归因候选按体系过滤）+ 诊断题库按体系隔离 | ~1.5 天 | P4-A |
| **P4-C 学而思数据集** | gen_xes_math.py 生成（七大模块体系）+ 校验 + 抽检 + 打包 | ~2-3 天 | P4-A（数据可先做） |
| **P4-D 跨体系映射** | 映射表 + AI 辅助对齐 + 确认页 + 跨体系训练推荐 | ~2 天 | P4-B/C，**用起来再定** |

### 8.8 风险与对策

| 风险 | 对策 |
| --- | --- |
| 学而思体系编排版权 | 个人/家庭学习使用风险低；如需分发**只发生成脚本不发数据**；文档标注来源 |
| 粒度不对齐（学而思专题 vs 课标知识点） | 映射类型支持 broader/narrower；不对齐点不强映射 |
| AI 生成准确性 | 抽检流程（英语数据集同款：生成 → 校验 → 抽样核对 → 打包） |
| 多体系数据量 | 每体系数百节点，SQLite 无压力；索引按 (taxonomy_id, subject, grade) |

### 8.9 待决策点

1. 学而思数据**AI 生成还是人工整理**？（建议：AI 生成 + 抽检，出活快）
2. **P4-D 跨体系映射**做不做？（建议：先 A/B/C 跑通，用起来再定）
3. 学而思范围：**小学全模块**还是按当前用户年级段？（建议：小学全模块，一次生成）

| 风险 | 影响 | 对策 |
| --- | --- | --- |
| 上游数据为 AI 生成初稿，未教师审核 | 归因可能不准 | 所有 AI 归因结果允许用户修正；导出报告标注"数据未经教师审核" |
| 知识点拆分粒度与实际教材不符 | 候选知识点匹配偏差 | 支持自定义知识点与教材版本对照表（mappings） |
| 上游 license 限制商用 | 转商业化受阻 | MVP 明确定位个人/教学；商业化前取得授权 |
| 上游数据更新频繁 | 用户本地数据过期 | 提供版本检查与一键更新；保留自定义修改 |
| 高中题未做盲解复核 | 参考答案可能有误 | AI 生成题不直接复用上游答案，独立生成并自验证 |
