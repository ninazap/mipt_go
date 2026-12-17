// Package cache реализует клиент Redis для кэширования ответов Ledger.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

// DefaultTimeout - таймаут подключения и одной операции Redis.
//
// Значения 100-300 мс выбраны сознательно: кэш - оптимизация, а не источник
// истины. Зависший Redis не должен задерживать запрос пользователя дольше
// этого времени. Таймаут применяется и к dial/read/write, и к контексту
// каждой команды.
const DefaultTimeout = 200 * time.Millisecond

// Client - обёртка над Redis-клиентом.
type Client struct {
	client  *redis.Client
	timeout time.Duration
}

// New подключается к Redis и проверяет соединение.
// Нулевой timeout заменяется на DefaultTimeout.
func New(ctx context.Context, addr string, db int, password string, timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	client := redis.NewClient(&redis.Options{
		Addr:                  addr,
		DB:                    db,
		Password:              password,
		DialTimeout:           timeout,
		ReadTimeout:           timeout,
		WriteTimeout:          timeout,
		PoolTimeout:           timeout,
		MaxRetries:            -1, // повторы отключены: ошибка кэша быстро возвращается вызывающему
		ContextTimeoutEnabled: true,
	})

	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}
	log.Printf("Successfully connected to Redis at %s (DB: %d, timeout: %v, retries: disabled)", addr, db, timeout)
	return &Client{client: client, timeout: timeout}, nil
}

// opContext ограничивает одну операцию Redis по времени.
func (c *Client) opContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, c.timeout)
}

// Get читает значение по ключу и разбирает его из JSON.
func (c *Client) Get(ctx context.Context, key string, value any) error {
	opCtx, cancel := c.opContext(ctx)
	defer cancel()
	data, err := c.client.Get(opCtx, key).Bytes()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return ErrCacheMiss
		}
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return err
	}
	return nil
}

// Set сохраняет значение в JSON с TTL.
func (c *Client) Set(ctx context.Context, key string, value any, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	opCtx, cancel := c.opContext(ctx)
	defer cancel()
	return c.client.Set(opCtx, key, data, ttl).Err()
}

// Delete удаляет значение по ключу.
func (c *Client) Delete(ctx context.Context, key string) error {
	opCtx, cancel := c.opContext(ctx)
	defer cancel()
	return c.client.Del(opCtx, key).Err()
}

// GetInt читает целочисленное значение (счётчик версии кэша).
func (c *Client) GetInt(ctx context.Context, key string) (int64, error) {
	opCtx, cancel := c.opContext(ctx)
	defer cancel()
	value, err := c.client.Get(opCtx, key).Int64()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return 0, ErrCacheMiss
		}
		return 0, err
	}
	return value, nil
}

// Incr атомарно увеличивает счётчик версии. В кластере INCR одной команды
// достаточно: общий для всех экземпляров Ledger ключ находится на одном шарде.
func (c *Client) Incr(ctx context.Context, key string) (int64, error) {
	opCtx, cancel := c.opContext(ctx)
	defer cancel()
	return c.client.Incr(opCtx, key).Result()
}

// Close закрывает соединение с Redis.
func (c *Client) Close() error {
	log.Println("Closing Redis connection")
	return c.client.Close()
}

// ErrCacheMiss - значения по ключу нет.
var ErrCacheMiss = errors.New("cache miss")
