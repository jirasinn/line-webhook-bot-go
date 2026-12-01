// Package storage has the real-database versions of bot.Store and bot.Deduper.
// They are optional: without MONGO_URI / REDIS_ADDR the app uses the in-memory
// versions from package bot.
package storage

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/jirasinn/line-webhook-bot-go/internal/bot"
)

const messagesCollection = "messages"

// messageDoc is the shape stored in MongoDB. bson tags are explicit so the
// stored field names never depend on driver defaults.
type messageDoc struct {
	UserID    string    `bson:"user_id"`
	Text      string    `bson:"text"`
	CreatedAt time.Time `bson:"created_at"`
}

// MongoStore saves incoming messages to MongoDB. It implements bot.Store.
type MongoStore struct {
	client *mongo.Client
	coll   *mongo.Collection
}

// NewMongoStore connects to MongoDB and checks the connection with a ping.
// The connection is closed with Close.
func NewMongoStore(ctx context.Context, uri, database string) (*MongoStore, error) {
	client, err := mongo.Connect(options.Client().
		ApplyURI(uri).
		SetServerSelectionTimeout(5 * time.Second))
	if err != nil {
		return nil, fmt.Errorf("mongo connect: %w", err)
	}

	// Connect does not contact the server; Ping proves it is reachable.
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx, nil); err != nil {
		_ = client.Disconnect(context.WithoutCancel(ctx))
		return nil, fmt.Errorf("mongo ping: %w", err)
	}

	return &MongoStore{client: client, coll: client.Database(database).Collection(messagesCollection)}, nil
}

// SaveMessage implements bot.Store.
func (s *MongoStore) SaveMessage(ctx context.Context, rec bot.MessageRecord) error {
	_, err := s.coll.InsertOne(ctx, messageDoc{UserID: rec.UserID, Text: rec.Text, CreatedAt: rec.At})
	if err != nil {
		return fmt.Errorf("mongo insert message: %w", err)
	}
	return nil
}

// Close disconnects from MongoDB.
func (s *MongoStore) Close(ctx context.Context) error {
	return s.client.Disconnect(ctx)
}
