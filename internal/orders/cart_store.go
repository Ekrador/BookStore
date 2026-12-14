package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const cartKeyPrefix = "bookstore:cart:"

// RedisCartStore хранит позиции корзины по ID гостевой сессии.
type RedisCartStore struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedisCartStore(client *redis.Client, ttl time.Duration) *RedisCartStore {
	return &RedisCartStore{client: client, ttl: ttl}
}

func (s *RedisCartStore) Get(ctx context.Context, sessionID string) ([]CartLine, error) {
	key := cartKeyPrefix + sessionID
	value, err := s.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return []CartLine{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read cart from Redis: %w", err)
	}

	items := make([]CartLine, 0)
	if err := json.Unmarshal([]byte(value), &items); err != nil {
		return nil, fmt.Errorf("decode cart from Redis: %w", err)
	}
	if err := s.client.Expire(ctx, key, s.ttl).Err(); err != nil {
		return nil, fmt.Errorf("refresh cart expiration in Redis: %w", err)
	}
	return items, nil
}

func (s *RedisCartStore) Put(ctx context.Context, sessionID string, items []CartLine) error {
	key := cartKeyPrefix + sessionID
	if len(items) == 0 {
		if err := s.client.Del(ctx, key).Err(); err != nil {
			return fmt.Errorf("clear cart in Redis: %w", err)
		}
		return nil
	}

	value, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("encode cart for Redis: %w", err)
	}
	if err := s.client.Set(ctx, key, value, s.ttl).Err(); err != nil {
		return fmt.Errorf("save cart to Redis: %w", err)
	}
	return nil
}
