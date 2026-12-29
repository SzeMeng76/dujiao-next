package queueadapter

import (
	"time"

	"github.com/dujiao-next/internal/queue"
)

// Queue 把到货提醒邮件端口适配到 asynq 队列。
type Queue struct {
	client *queue.Client
}

// New 创建队列适配器。
func New(client *queue.Client) *Queue {
	return &Queue{client: client}
}

// EnqueueRestockSubscriptionEmail 投递补货邮件任务。
func (q *Queue) EnqueueRestockSubscriptionEmail(subscriptionID uint, delay time.Duration) error {
	if q == nil || q.client == nil || subscriptionID == 0 {
		return nil
	}
	return q.client.EnqueueRestockSubscriptionEmail(queue.RestockSubscriptionEmailPayload{SubscriptionID: subscriptionID}, delay)
}
