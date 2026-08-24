package config

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"translate/backend/models"
)

func ConnectDatabase(uri string) (*mongo.Client, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}

	if err := client.Ping(ctx, nil); err != nil {
		return nil, err
	}

	return client, nil
}

func EnsureCollection(client *mongo.Client, databaseName, collectionName string) error {
	if client == nil {
		return fmt.Errorf("mongo client tidak tersedia")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	database := client.Database(databaseName)
	collectionNames, err := database.ListCollectionNames(ctx, bson.D{{}})
	if err != nil {
		return err
	}

	for _, existingName := range collectionNames {
		if existingName == collectionName {
			return nil
		}
	}

	if err := database.CreateCollection(ctx, collectionName); err != nil {
		return err
	}

	return nil
}

func SeedHistoryIfEmpty(client *mongo.Client, databaseName, collectionName string) error {
	if client == nil {
		return fmt.Errorf("mongo client tidak tersedia")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	collection := client.Database(databaseName).Collection(collectionName)
	count, err := collection.CountDocuments(ctx, bson.D{})
	if err != nil {
		return err
	}

	if count > 0 {
		return nil
	}

	seed := models.History{
		OriginalText:   "Seed data",
		TranslatedText: "Seed data",
		SourceLang:     "system",
		TargetLang:     "system",
	}

	if _, err := collection.InsertOne(ctx, seed); err != nil {
		return err
	}

	return nil
}
