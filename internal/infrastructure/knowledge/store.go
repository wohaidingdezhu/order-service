// Package knowledge 管理独立的本机 pgvector 文档索引，不连接订单库。
package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"order-service/internal/infrastructure/ollama"
)

type Store struct {
	db        *pgxpool.Pool
	version   string
	documents map[string]string
}

// 文档或模型标签变化后自动换版本。旧服务仍按原版本读取，缺少索引时走本地回退。
func Open(ctx context.Context, documents map[string]string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig("postgres://guide@127.0.0.1:15449/knowledge?sslmode=disable")
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.Password = os.Getenv("GUIDE_PASSWORD")
	if cfg.ConnConfig.Password == "" {
		return nil, errors.New("请先运行 make guide-up")
	}
	cfg.MaxConns = 3
	cfg.ConnConfig.ConnectTimeout = time.Second
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	data, _ := json.Marshal(documents)
	return &Store{db: db, documents: documents, version: fmt.Sprintf("%s:%x", ollama.EmbedModel, sha256.Sum256(data))}, nil
}

func (s *Store) Close() { s.db.Close() }

// Index 先完成耗时的向量化，再开启短事务。八条资料用精确扫描即可。
func (s *Store) Index(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS vector;
 CREATE TABLE IF NOT EXISTS guide_chunks(
   version text NOT NULL, topic text NOT NULL, excerpt text NOT NULL,
   embedding vector(1024) NOT NULL, PRIMARY KEY(version,topic)
 )`)
	if err != nil {
		return err
	}
	var count int
	if err = s.db.QueryRow(ctx, "SELECT count(*) FROM guide_chunks WHERE version=$1", s.version).Scan(&count); err != nil {
		return err
	}
	if count == len(s.documents) {
		return nil
	}
	ids := make([]string, 0, len(s.documents))
	for id := range s.documents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	lines := make([]string, len(ids))
	for i, id := range ids {
		lines[i] = s.documents[id]
	}
	vectors, err := ollama.Embed(ctx, lines)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for i, id := range ids {
		data, _ := json.Marshal(vectors[i])
		_, err = tx.Exec(ctx, `INSERT INTO guide_chunks(version,topic,excerpt,embedding) VALUES ($1,$2,$3,$4::text::vector)
    ON CONFLICT(version,topic) DO NOTHING`, s.version, id, lines[i], string(data))
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Search 用参数传向量。<=> 得到余弦距离，1 减距离才是相似度。
// 同时取第二名，便于上层拒绝两个主题过于接近的问题。
func (s *Store) Search(ctx context.Context, q string) (string, float64, float64, error) {
	vectors, err := ollama.Embed(ctx, []string{q})
	if err != nil {
		return "", 0, 0, err
	}
	data, _ := json.Marshal(vectors[0])
	rows, err := s.db.Query(ctx, `SELECT topic,1-(embedding <=> $1::text::vector) FROM guide_chunks
 WHERE version=$2 ORDER BY embedding <=> $1::text::vector,topic LIMIT 2`, string(data), s.version)
	if err != nil {
		return "", 0, 0, err
	}
	defer rows.Close()
	var id string
	var score [2]float64
	for i := range score {
		if !rows.Next() {
			if err := rows.Err(); err != nil {
				return "", 0, 0, err
			}
			return "", 0, 0, errors.New("文档索引不完整，请运行 make guide-up")
		}
		var key string
		if err = rows.Scan(&key, &score[i]); err != nil {
			return "", 0, 0, err
		}
		if i == 0 {
			id = key
		}
	}
	return id, score[0], score[0] - score[1], rows.Err()
}
