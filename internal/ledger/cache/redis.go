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

// Client - обёртка над Redis-клиентом.
type Client struct {
	client *redis.Client
}

// New подключается к Redis и проверяет соединение.
func New(ctx context.Context, addr string, db int, password string) (*Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     addr,
		DB:       db,
		Password: password,
	})
	if err := client.Ping(ctx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}
	log.Printf("Successfully connected to Redis at %s (DB: %d)", addr, db)
	return &Client{client: client}, nil
}

// Get читает значение по ключу и разбирает его из JSON.
func (c *Client) Get(ctx context.Context, key string, value any) error {
	data, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return ErrCacheMiss
		}
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return err
	}
	log.Printf("Cache hit: %s", key)
	return nil
}

// Set сохраняет значение в JSON с TTL.
func (c *Client) Set(ctx context.Context, key string, value any, ttl time.Duration) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := c.client.Set(ctx, key, data, ttl).Err(); err != nil {
		return err
	}
	log.Printf("Cache set: %s (TTL: %v)", key, ttl)
	return nil
}

// Delete удаляет значение по ключу.
func (c *Client) Delete(ctx context.Context, key string) error {
	return c.client.Del(ctx, key).Err()
}

// Close закрывает соединение с Redis.
func (c *Client) Close() error {
	log.Println("Closing Redis connection")
	return c.client.Close()
}

// ErrCacheMiss - значения по ключу нет.
var ErrCacheMiss = errors.New("cache miss")
