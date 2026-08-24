package routes

import (
	"github.com/gofiber/fiber/v2"
	"go.mongodb.org/mongo-driver/mongo"

	"translate/backend/controller"
)

func SetupRoutes(app *fiber.App, historyCollection *mongo.Collection) {
	api := app.Group("/api")
	api.Get("/health", controller.Health(historyCollection))
	api.Post("/translate", controller.Translate(historyCollection))
	api.Get("/history", controller.History(historyCollection))
}
