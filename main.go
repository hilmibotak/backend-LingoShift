package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/joho/godotenv"

	"translate/backend/config"
	"translate/backend/routes"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println(".env file not found, using system environment")
	}

	mongoURI := os.Getenv("MONGODB_URI")
	if mongoURI == "" {
		mongoURI = "mongodb://localhost:27017"
	}

	mongoDatabase := os.Getenv("MONGODB_DB")
	if mongoDatabase == "" {
		mongoDatabase = "lingoshift"
	}

	client, err := config.ConnectDatabase(mongoURI)
	if err != nil {
		log.Fatalf("failed to connect to MongoDB: %v", err)
	}
	if err := config.EnsureCollection(client, mongoDatabase, "histories"); err != nil {
		log.Fatalf("failed to ensure MongoDB collection: %v", err)
	}
	if err := config.SeedHistoryIfEmpty(client, mongoDatabase, "histories"); err != nil {
		log.Fatalf("failed to seed MongoDB history data: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = client.Disconnect(ctx)
	}()

	app := fiber.New()
	app.Use(cors.New(cors.Config{
		AllowOrigins: "*",
		AllowHeaders: "Origin, Content-Type, Accept, Authorization",
		AllowMethods: "GET,POST,PUT,DELETE,OPTIONS",
	}))

	historyCollection := client.Database(mongoDatabase).Collection("histories")
	routes.SetupRoutes(app, historyCollection)

	port := os.Getenv("PORT")
	if port == "" {
		port = "3001"
	}

	log.Printf("server running on :%s", port)
	if err := app.Listen(":" + port); err != nil {
		log.Fatalf("failed to start server: %v", err)
	}
}
