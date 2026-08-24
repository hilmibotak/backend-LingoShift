package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"translate/backend/models"
)

type TranslateRequest struct {
	Text       string `json:"text"`
	SourceLang string `json:"sourceLang"`
	TargetLang string `json:"targetLang"`
}

type TranslateResponse struct {
	OriginalText   string `json:"originalText"`
	SourceLang     string `json:"sourceLang"`
	TargetLang     string `json:"targetLang"`
	TranslatedText string `json:"translatedText"`
}

type translationAPIRequest struct {
	Q      string `json:"q"`
	Source string `json:"source"`
	Target string `json:"target"`
	Format string `json:"format"`
}

type translationAPIResponse struct {
	TranslatedText string `json:"translatedText"`
}

type googleTranslateResponse struct {
	Data struct {
		Translations []struct {
			TranslatedText string `json:"translatedText"`
		} `json:"translations"`
	} `json:"data"`
}

type googleTranslateErrorResponse struct {
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Errors  []struct {
			Message string `json:"message"`
			Reason  string `json:"reason"`
		} `json:"errors"`
	} `json:"error"`
}

func Translate(historyCollection *mongo.Collection) fiber.Handler {
	return func(c *fiber.Ctx) error {
		var req TranslateRequest
		if err := c.BodyParser(&req); err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"message": "payload JSON tidak valid",
			})
		}

		if strings.TrimSpace(req.Text) == "" || strings.TrimSpace(req.SourceLang) == "" || strings.TrimSpace(req.TargetLang) == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
				"message": "text, sourceLang, dan targetLang wajib diisi",
			})
		}

		translatedText, err := requestTranslation(req)
		if err != nil {
			return c.Status(fiber.StatusBadGateway).JSON(fiber.Map{
				"message": err.Error(),
			})
		}

		history := models.History{
			OriginalText:   req.Text,
			TranslatedText: translatedText,
			SourceLang:     req.SourceLang,
			TargetLang:     req.TargetLang,
		}

		if historyCollection != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			if _, err := historyCollection.InsertOne(ctx, history); err != nil {
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
					"message": "gagal menyimpan history terjemahan",
				})
			}
		}

		response := TranslateResponse{
			OriginalText:   req.Text,
			SourceLang:     req.SourceLang,
			TargetLang:     req.TargetLang,
			TranslatedText: translatedText,
		}

		return c.Status(fiber.StatusOK).JSON(response)
	}
}

func History(historyCollection *mongo.Collection) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if historyCollection == nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"message": "koneksi history belum tersedia",
			})
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		cursor, err := historyCollection.Find(
			ctx,
			bson.D{},
			options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}),
		)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"message": "gagal mengambil history terjemahan",
			})
		}
		defer cursor.Close(ctx)

		histories := make([]models.History, 0)
		for cursor.Next(ctx) {
			var history models.History
			if err := cursor.Decode(&history); err != nil {
				return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
					"message": "gagal membaca history terjemahan",
				})
			}
			histories = append(histories, history)
		}

		if err := cursor.Err(); err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
				"message": "gagal memproses history terjemahan",
			})
		}

		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"data": histories,
		})
	}
}

func Health(historyCollection *mongo.Collection) fiber.Handler {
	return func(c *fiber.Ctx) error {
		status := fiber.Map{
			"status": "ok",
		}

		databaseName := strings.TrimSpace(os.Getenv("MONGODB_DB"))
		if databaseName == "" {
			databaseName = "lingoshift"
		}
		collectionName := "histories"

		provider := strings.ToLower(strings.TrimSpace(os.Getenv("TRANSLATION_PROVIDER")))
		apiURL := strings.TrimSpace(os.Getenv("TRANSLATION_API_URL"))
		apiKeyConfigured := strings.TrimSpace(os.Getenv("TRANSLATION_API_KEY")) != ""

		if provider == "" {
			if apiKeyConfigured {
				provider = "google"
			} else {
				provider = "argos"
			}
		}

		translationStatus := fiber.Map{
			"provider":            provider,
			"apiURLConfigured":    apiURL != "",
			"apiKeyConfigured":    apiKeyConfigured,
			"apiKeyRequired":      provider == "google",
			"providerReady":       true,
			"providerDescription": "translation provider configuration loaded",
		}

		if provider == "google" {
			translationStatus["apiURL"] = func() string {
				if apiURL == "" {
					return "https://translation.googleapis.com/language/translate/v2"
				}
				return apiURL
			}()
			translationStatus["providerReady"] = apiKeyConfigured
			if !apiKeyConfigured {
				translationStatus["warning"] = "TRANSLATION_API_KEY belum diisi"
			}
		} else {
			translationStatus["apiURL"] = func() string {
				if apiURL == "" {
					return "https://translate.argosopentech.com/translate"
				}
				return apiURL
			}()
		}

		status["translation"] = translationStatus

		if historyCollection == nil {
			status["mongodb"] = "unavailable"
			return c.Status(fiber.StatusOK).JSON(status)
		}

		status["mongodbDatabase"] = databaseName
		status["mongodbCollection"] = collectionName

		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()

		if err := historyCollection.Database().Client().Ping(ctx, nil); err != nil {
			status["mongodb"] = "down"
			status["mongodbError"] = err.Error()
			return c.Status(fiber.StatusServiceUnavailable).JSON(status)
		}

		collectionNames, err := historyCollection.Database().ListCollectionNames(ctx, bson.M{})
		if err != nil {
			status["mongodb"] = "up"
			status["historyCollectionExists"] = "unknown"
			status["mongodbWarning"] = err.Error()
			return c.Status(fiber.StatusOK).JSON(status)
		}

		historyCollectionExists := false
		for _, name := range collectionNames {
			if name == collectionName {
				historyCollectionExists = true
				break
			}
		}

		status["mongodb"] = "up"
		status["historyCollectionExists"] = historyCollectionExists
		return c.Status(fiber.StatusOK).JSON(status)
	}
}

func requestTranslation(req TranslateRequest) (string, error) {
	apiKey := strings.TrimSpace(os.Getenv("TRANSLATION_API_KEY"))
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("TRANSLATION_PROVIDER")))
	if provider == "" {
		if apiKey != "" {
			provider = "google"
		} else {
			provider = "argos"
		}
	}

	if provider == "google" {
		if apiKey == "" {
			return "", fmt.Errorf("TRANSLATION_API_KEY wajib diisi untuk provider google")
		}

		googleURL := os.Getenv("TRANSLATION_API_URL")
		if googleURL == "" {
			googleURL = "https://translation.googleapis.com/language/translate/v2"
		}

		form := url.Values{}
		form.Set("q", req.Text)
		form.Set("source", req.SourceLang)
		form.Set("target", req.TargetLang)
		form.Set("format", "text")
		form.Set("key", apiKey)

		request, err := http.NewRequest(http.MethodPost, googleURL, strings.NewReader(form.Encode()))
		if err != nil {
			return "", fmt.Errorf("gagal membuat request terjemahan: %w", err)
		}
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		client := &http.Client{Timeout: 15 * time.Second}
		response, err := client.Do(request)
		if err != nil {
			return "", fmt.Errorf("gagal memanggil API terjemahan: %w", err)
		}
		defer response.Body.Close()

		responseBody, err := io.ReadAll(response.Body)
		if err != nil {
			return "", fmt.Errorf("gagal membaca respons API terjemahan: %w", err)
		}

		if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
			var apiError googleTranslateErrorResponse
			if err := json.Unmarshal(responseBody, &apiError); err == nil && apiError.Error.Message != "" {
				detail := apiError.Error.Message
				if len(apiError.Error.Errors) > 0 {
					detail = apiError.Error.Errors[0].Message
				}
				return "", fmt.Errorf("Google Translate API mengembalikan status %d: %s", response.StatusCode, detail)
			}
			return "", fmt.Errorf("API terjemahan mengembalikan status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
		}

		var translated googleTranslateResponse
		if err := json.Unmarshal(responseBody, &translated); err != nil {
			return "", fmt.Errorf("gagal membaca hasil terjemahan: %w", err)
		}

		if len(translated.Data.Translations) == 0 || strings.TrimSpace(translated.Data.Translations[0].TranslatedText) == "" {
			return "", fmt.Errorf("hasil terjemahan kosong dari API")
		}

		return translated.Data.Translations[0].TranslatedText, nil
	}

	primaryEndpoint := strings.TrimSpace(os.Getenv("TRANSLATION_API_URL"))
	if primaryEndpoint == "" {
		primaryEndpoint = "https://translate.argosopentech.com/translate"
	}

	fallbackEndpoint := strings.TrimSpace(os.Getenv("TRANSLATION_FALLBACK_API_URL"))
	if fallbackEndpoint == "" {
		fallbackEndpoint = "https://translate.googleapis.com/translate_a/single"
	}

	endpoints := []string{primaryEndpoint}
	if fallbackEndpoint != "" && fallbackEndpoint != primaryEndpoint {
		endpoints = append(endpoints, fallbackEndpoint)
	}

	var lastErr error
	for _, endpoint := range endpoints {
		translatedText, err := requestFreeTranslation(req, endpoint)
		if err == nil {
			return translatedText, nil
		}
		lastErr = err
	}

	if lastErr != nil {
		return "", lastErr
	}

	return "", fmt.Errorf("gagal menerjemahkan teks")
}

func requestFreeTranslation(req TranslateRequest, endpoint string) (string, error) {
	if strings.Contains(endpoint, "translate.googleapis.com/translate_a/single") {
		return requestGoogleFreeTranslation(req, endpoint)
	}

	payload := translationAPIRequest{
		Q:      req.Text,
		Source: req.SourceLang,
		Target: req.TargetLang,
		Format: "text",
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("gagal menyiapkan request terjemahan: %w", err)
	}

	request, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("gagal membuat request terjemahan: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("gagal memanggil API terjemahan: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return "", fmt.Errorf("gagal membaca respons API terjemahan: %w", err)
	}

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("API terjemahan mengembalikan status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}

	var translated translationAPIResponse
	if err := json.Unmarshal(responseBody, &translated); err != nil {
		return "", fmt.Errorf("gagal membaca hasil terjemahan: %w", err)
	}

	if strings.TrimSpace(translated.TranslatedText) == "" {
		return "", fmt.Errorf("hasil terjemahan kosong dari API")
	}

	return translated.TranslatedText, nil
}

func requestGoogleFreeTranslation(req TranslateRequest, endpoint string) (string, error) {
	parsedURL, err := url.Parse(endpoint)
	if err != nil {
		return "", fmt.Errorf("gagal membaca URL fallback terjemahan: %w", err)
	}

	query := parsedURL.Query()
	query.Set("client", "gtx")
	query.Set("sl", req.SourceLang)
	query.Set("tl", req.TargetLang)
	query.Set("dt", "t")
	query.Set("q", req.Text)
	parsedURL.RawQuery = query.Encode()

	request, err := http.NewRequest(http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return "", fmt.Errorf("gagal membuat request fallback Google: %w", err)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return "", fmt.Errorf("gagal memanggil fallback Google: %w", err)
	}
	defer response.Body.Close()

	responseBody, err := io.ReadAll(response.Body)
	if err != nil {
		return "", fmt.Errorf("gagal membaca respons fallback Google: %w", err)
	}

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("fallback Google mengembalikan status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}

	var translated []any
	if err := json.Unmarshal(responseBody, &translated); err != nil {
		return "", fmt.Errorf("gagal membaca hasil fallback Google: %w", err)
	}

	if len(translated) == 0 {
		return "", fmt.Errorf("hasil fallback Google kosong")
	}

	var segments []string
	firstItem, ok := translated[0].([]any)
	if !ok || len(firstItem) == 0 {
		return "", fmt.Errorf("hasil fallback Google kosong")
	}

	for _, part := range firstItem {
		segment, ok := part.([]any)
		if !ok || len(segment) == 0 {
			continue
		}
		if translatedPart, ok := segment[0].(string); ok && translatedPart != "" {
			segments = append(segments, translatedPart)
		}
	}

	if len(segments) == 0 {
		return "", fmt.Errorf("hasil fallback Google kosong")
	}

	return strings.Join(segments, ""), nil
}
