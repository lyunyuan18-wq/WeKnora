// Package pipeline outbox 投递器与 Asynq 加工 Worker(方案 §4.8 的 demo 版)。
package pipeline

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/hibiken/asynq"

	"minidemo/internal/store"
)

const (
	QueuePipeline = "pipeline"
	QueueWiki     = "wiki"
)

// Dispatcher 轮询 PG outbox,把待投递事件写入 Asynq(Redis 不可用时滞留,恢复后补投)。
type Dispatcher struct {
	DB     *store.DB
	Client *asynq.Client
}

func queueOf(jobType string) string {
	if jobType == "wiki:sync" {
		return QueueWiki
	}
	return QueuePipeline
}

func (d *Dispatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		err := d.DB.ClaimPendingJobs(ctx, 50, func(j store.Job) error {
			_, err := d.Client.EnqueueContext(ctx, asynq.NewTask(j.Type, j.Payload),
				asynq.TaskID(j.DedupeKey), asynq.MaxRetry(3), asynq.Queue(queueOf(j.Type)),
				asynq.Timeout(5*time.Minute))
			if errors.Is(err, asynq.ErrTaskIDConflict) {
				return nil // 同标识任务已在队列,合并
			}
			return err
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("[dispatcher] 投递失败(下轮补投): %v", err)
		}
	}
}

func NewAsynqClient(redisAddr string) *asynq.Client {
	return asynq.NewClient(asynq.RedisClientOpt{Addr: redisAddr})
}

func NewAsynqServer(redisAddr string) *asynq.Server {
	return asynq.NewServer(asynq.RedisClientOpt{Addr: redisAddr}, asynq.Config{
		Concurrency: 4,
		Queues:      map[string]int{QueuePipeline: 2, QueueWiki: 1},
	})
}
