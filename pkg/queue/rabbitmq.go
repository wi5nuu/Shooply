package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/rs/zerolog/log"
	"github.com/shopee-clone/backend/pkg/config"
)

// EventType defines the type of domain event.
type EventType string

const (
	EventOrderCreated         EventType = "order.created"
	EventOrderPaid            EventType = "order.paid"
	EventOrderShipped         EventType = "order.shipped"
	EventOrderDelivered       EventType = "order.delivered"
	EventOrderCancelled       EventType = "order.cancelled"
	EventOrderRefunded        EventType = "order.refunded"
	EventPaymentReceived      EventType = "payment.received"
	EventPaymentFailed        EventType = "payment.failed"
	EventLowStockAlert        EventType = "inventory.low_stock"
	EventFlashSaleStart       EventType = "flash_sale.start"
	EventUserRegistered       EventType = "user.registered"
	EventPasswordResetRequest EventType = "user.password_reset_request"
)

// Message is the standard event envelope published to RabbitMQ.
type Message struct {
	ID          string    `json:"id"`
	Type        EventType `json:"type"`
	AggregateID string    `json:"aggregate_id"`
	Payload     any       `json:"payload"`
	Timestamp   time.Time `json:"timestamp"`
	TraceID     string    `json:"trace_id,omitempty"`
	RequestID   string    `json:"request_id,omitempty"`
}

// Client wraps RabbitMQ connection and channel management.
type Client struct {
	conn     *amqp.Connection
	channel  *amqp.Channel
	exchange string
}

// NewRabbitMQ creates a new RabbitMQ client with topic exchange setup.
func NewRabbitMQ(cfg config.RabbitMQConfig) (*Client, error) {
	conn, err := amqp.Dial(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to RabbitMQ: %w", err)
	}

	ch, err := conn.Channel()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to open RabbitMQ channel: %w", err)
	}

	// Declare topic exchange for event routing
	if err := ch.ExchangeDeclare(
		cfg.Exchange, // name
		"topic",      // type
		true,         // durable
		false,        // auto-deleted
		false,        // internal
		false,        // no-wait
		nil,
	); err != nil {
		return nil, fmt.Errorf("failed to declare exchange: %w", err)
	}

	// Set QoS for fair dispatch
	if err := ch.Qos(cfg.PrefetchCount, 0, false); err != nil {
		return nil, fmt.Errorf("failed to set QoS: %w", err)
	}

	log.Info().Str("exchange", cfg.Exchange).Msg("RabbitMQ connected")
	return &Client{conn: conn, channel: ch, exchange: cfg.Exchange}, nil
}

// Publish sends an event message to the topic exchange.
func (c *Client) Publish(ctx context.Context, routingKey string, msg Message) error {
	msg.Timestamp = time.Now().UTC()

	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("failed to marshal message: %w", err)
	}

	return c.channel.PublishWithContext(ctx,
		c.exchange, // exchange
		routingKey, // routing key
		false,      // mandatory
		false,      // immediate
		amqp.Publishing{
			ContentType:  "application/json",
			Body:         body,
			DeliveryMode: amqp.Persistent,
			MessageId:    msg.ID,
			Timestamp:    msg.Timestamp,
		},
	)
}

// ConsumeConfig defines a consumer binding.
type ConsumeConfig struct {
	QueueName    string
	BindingKey   string // topic pattern e.g. "order.*"
	DeadLetterEx string // DLX name for failed messages
	MaxRetries   int
}

// Handler processes a received message. Return error to NACK and retry.
type Handler func(ctx context.Context, msg Message) error

// Consume sets up a queue with DLX and starts consuming messages.
func (c *Client) Consume(ctx context.Context, cfg ConsumeConfig, handler Handler) error {
	// Declare dead letter exchange
	dlxName := cfg.QueueName + ".dlx"
	if err := c.channel.ExchangeDeclare(dlxName, "direct", true, false, false, false, nil); err != nil {
		return fmt.Errorf("failed to declare DLX: %w", err)
	}

	// Declare DLQ
	dlqName := cfg.QueueName + ".dlq"
	if _, err := c.channel.QueueDeclare(dlqName, true, false, false, false, nil); err != nil {
		return fmt.Errorf("failed to declare DLQ: %w", err)
	}
	if err := c.channel.QueueBind(dlqName, cfg.QueueName, dlxName, false, nil); err != nil {
		return fmt.Errorf("failed to bind DLQ: %w", err)
	}

	// Declare main queue with DLX config
	args := amqp.Table{
		"x-dead-letter-exchange":    dlxName,
		"x-dead-letter-routing-key": cfg.QueueName,
	}
	if _, err := c.channel.QueueDeclare(cfg.QueueName, true, false, false, false, args); err != nil {
		return fmt.Errorf("failed to declare queue: %w", err)
	}

	if err := c.channel.QueueBind(cfg.QueueName, cfg.BindingKey, c.exchange, false, nil); err != nil {
		return fmt.Errorf("failed to bind queue: %w", err)
	}

	deliveries, err := c.channel.Consume(cfg.QueueName, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("failed to start consuming: %w", err)
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				log.Info().Str("queue", cfg.QueueName).Msg("Consumer shutting down")
				return
			case d, ok := <-deliveries:
				if !ok {
					log.Warn().Str("queue", cfg.QueueName).Msg("Delivery channel closed")
					return
				}

				var msg Message
				if err := json.Unmarshal(d.Body, &msg); err != nil {
					log.Error().Err(err).Msg("Failed to unmarshal message, sending to DLQ")
					_ = d.Nack(false, false)
					continue
				}

				retryCount, _ := d.Headers["x-retry-count"].(int32)
				if err := handler(ctx, msg); err != nil {
					log.Error().
						Err(err).
						Str("event_type", string(msg.Type)).
						Int32("retry_count", retryCount).
						Msg("Handler failed")

					if int(retryCount) >= cfg.MaxRetries {
						log.Error().Str("msg_id", msg.ID).Msg("Max retries exceeded, sending to DLQ")
						_ = d.Nack(false, false)
					} else {
						_ = d.Nack(false, true) // requeue
					}
					continue
				}

				_ = d.Ack(false)
			}
		}
	}()

	return nil
}

// Close gracefully closes the RabbitMQ channel and connection.
func (c *Client) Close() {
	if c.channel != nil {
		_ = c.channel.Close()
	}
	if c.conn != nil {
		_ = c.conn.Close()
	}
}
