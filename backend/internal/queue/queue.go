package queue

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// Task 状态常量。
const (
	StatusPending   = "pending"
	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Task 异步任务。
type Task struct {
	ID        string `json:"task_id"`
	Type      string `json:"type"`
	Payload   any    `json:"payload,omitempty"`
	Status    string `json:"status"`
	Progress  int    `json:"progress"`
	Result    any    `json:"result,omitempty"`
	Error     string `json:"error,omitempty"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

// clone 返回任务副本（避免外部并发读写竞争）。
func (t *Task) clone() *Task {
	c := *t
	return &c
}

// Handler 任务处理器：返回结果或错误；实现可调用 SetProgress 汇报进度。
type Handler func(ctx context.Context, t *Task, progress func(p int)) (any, error)

// Queue 进程内异步任务队列。
type Queue struct {
	mu       sync.RWMutex
	tasks    map[string]*Task
	handlers map[string]Handler
	ch       chan *Task
	workers  int
	logger   *zap.Logger
	wg       sync.WaitGroup
	done     chan struct{}
	stopped  bool
}

// New 创建队列。maxConcurrent 为并发数（AI 任务建议 2）。
func New(maxConcurrent int, logger *zap.Logger) *Queue {
	if maxConcurrent <= 0 {
		maxConcurrent = 2
	}
	q := &Queue{
		tasks:    map[string]*Task{},
		handlers: map[string]Handler{},
		ch:       make(chan *Task, 256),
		workers:  maxConcurrent,
		logger:   logger,
		done:     make(chan struct{}),
	}
	return q
}

// Start 启动 worker 协程。
func (q *Queue) Start() {
	for i := 0; i < q.workers; i++ {
		q.wg.Add(1)
		go q.worker()
	}
}

// HasActiveTask 是否存在指定类型且 payload 匹配的活跃任务（待执行/执行中）。
// 用于同源互斥（如同一错题不允许并发生成训练题）。
func (q *Queue) HasActiveTask(taskType string, match func(any) bool) bool {
	q.mu.RLock()
	defer q.mu.RUnlock()
	for _, t := range q.tasks {
		if t.Type != taskType {
			continue
		}
		if t.Status == StatusPending || t.Status == StatusRunning {
			if match == nil || match(t.Payload) {
				return true
			}
		}
	}
	return false
}

// Stop 停止队列（等待正在执行的任务完成）。
func (q *Queue) Stop() {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return
	}
	q.stopped = true
	q.mu.Unlock()
	close(q.done)
	q.wg.Wait()
}

// Register 注册任务类型处理器。
func (q *Queue) Register(taskType string, h Handler) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.handlers[taskType] = h
}

// Submit 提交任务，返回任务 ID。payload 为任务参数（handler 内自行断言类型）。
func (q *Queue) Submit(taskType string, payload any) (*Task, error) {
	q.mu.Lock()
	if q.stopped {
		q.mu.Unlock()
		return nil, context.Canceled
	}
	now := time.Now().UnixMilli()
	t := &Task{
		ID:        "t_" + uuid.NewString()[:8],
		Type:      taskType,
		Payload:   payload,
		Status:    StatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	q.tasks[t.ID] = t
	q.mu.Unlock()

	select {
	case q.ch <- t.clone():
		return t.clone(), nil
	default:
		q.mu.Lock()
		delete(q.tasks, t.ID)
		q.mu.Unlock()
		return nil, context.Canceled
	}
}

// Get 查询任务。
func (q *Queue) Get(id string) (*Task, bool) {
	q.mu.RLock()
	defer q.mu.RUnlock()
	t, ok := q.tasks[id]
	if !ok {
		return nil, false
	}
	return t.clone(), true
}

func (q *Queue) worker() {
	defer q.wg.Done()
	for {
		select {
		case <-q.done:
			return
		case t := <-q.ch:
			q.execute(t)
		}
	}
}

func (q *Queue) execute(t *Task) {
	q.mu.RLock()
	h, ok := q.handlers[t.Type]
	q.mu.RUnlock()
	if !ok {
		q.finish(t.ID, StatusFailed, nil, "未注册的任务类型: "+t.Type)
		return
	}

	q.mu.Lock()
	if cur, ok := q.tasks[t.ID]; ok {
		cur.Status = StatusRunning
		cur.UpdatedAt = time.Now().UnixMilli()
	}
	q.mu.Unlock()

	// 任务级超时：提取任务上限 120s
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	progress := func(p int) {
		if p < 0 {
			p = 0
		}
		if p > 100 {
			p = 100
		}
		q.mu.Lock()
		if cur, ok := q.tasks[t.ID]; ok && cur.Status == StatusRunning {
			cur.Progress = p
			cur.UpdatedAt = time.Now().UnixMilli()
		}
		q.mu.Unlock()
	}

	progress(10)
	result, err := h(ctx, t, progress)
	if err != nil {
		q.finish(t.ID, StatusFailed, nil, err.Error())
		return
	}
	q.finish(t.ID, StatusSucceeded, result, "")
}

func (q *Queue) finish(id, status string, result any, errMsg string) {
	q.mu.Lock()
	if t, ok := q.tasks[id]; ok {
		t.Status = status
		t.Result = result
		t.Error = errMsg
		t.Progress = 100
		t.UpdatedAt = time.Now().UnixMilli()
	}
	q.mu.Unlock()
	if status == StatusFailed && q.logger != nil {
		q.logger.Warn("任务失败", zap.String("task_id", id), zap.String("error", errMsg))
	}
}

// Cleanup 清理超过 maxAge 的已完成任务。
func (q *Queue) Cleanup(maxAge time.Duration) {
	cutoff := time.Now().Add(-maxAge).UnixMilli()
	q.mu.Lock()
	for id, t := range q.tasks {
		if (t.Status == StatusSucceeded || t.Status == StatusFailed || t.Status == StatusCancelled) && t.UpdatedAt < cutoff {
			delete(q.tasks, id)
		}
	}
	q.mu.Unlock()
}
