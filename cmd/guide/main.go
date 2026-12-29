// Command guide 为公开的商店手册建立本机向量索引。
package main

import (
	"context"
	"log"
	"order-service/internal/infrastructure/knowledge"
	"order-service/internal/usecase/assistant"
	"time"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	docs := assistant.Documents()
	store, err := knowledge.Open(ctx, docs)
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()
	if err = store.Index(ctx); err != nil {
		log.Fatal(err)
	}
	log.Printf("向量索引已就绪，共 %d 段公开资料", len(docs))
}
