package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"

	"github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/joho/godotenv"
)

// Constants for the OpenCage API
const apiBaseURL = "https://api.opencagedata.com/geocode/v1/json"

// --- Structs for Parsing the JSON Response ---
type Response struct {
	Results []*Result `json:"results"`
	Status  *Status   `json:"status"`
}

type Result struct {
	Formatted *string   `json:"formatted"`
	Geometry  *Geometry `json:"geometry"`
}

type Geometry struct {
	Lat *float64 `json:"lat"`
	Lng *float64 `json:"lng"`
}

type Status struct {
	Code    *int    `json:"code"`
	Message *string `json:"message"`
}

// --- Main Application Logic ---
func main() {
	// Load the .env file
	loadEnv()
	// Retrieve API keys from environment variables
	openCageKey := os.Getenv("OPENCAGE_API_KEY")
	if openCageKey == "" {
		log.Fatal("Error: OPENCAGE_API_KEY not found in .env file.")
	}

	telegramKey := os.Getenv("TELEGRAM_BOT_TOKEN") // <-- ADDED: Get Telegram Token
	if telegramKey == "" {
		log.Fatal("Error: TELEGRAM_BOT_TOKEN not found in .env file.")
	}

	// --- Bot Initialization ---
	bot, err := tgbotapi.NewBotAPI(telegramKey)
	if err != nil {
		log.Panic(err)
	}

	bot.Debug = true // Set to true for more verbose logging
	log.Printf("Authorized on account %s", bot.Self.UserName)

	// --- Set up update channel ---
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60
	updates := bot.GetUpdatesChan(u)

	// --- Main Bot Loop ---
	// Listen for and process updates
	for update := range updates {
		// Ignore any non-Message updates
		if update.Message == nil {
			continue
		}

		// Check if the message is a command
		if update.Message.IsCommand() {
			handleCommand(bot, update.Message)
			continue
		}

		// Process regular text messages (the user's query)
		handleMessage(bot, update.Message, openCageKey)
	}
}

// handleCommand processes bot commands like /start
func handleCommand(bot *tgbotapi.BotAPI, msg *tgbotapi.Message) {
	var replyText string
	switch msg.Command() {
	case "start":
		replyText = "Greetings, I'm a bot capable of conducting forward & reverse geocoding. Provide an address (like 'Eiffel Tower') or coordinates (like '48.85, 2.29') and you'll get the result."
	case "help":
		replyText = "Just send me an address or a pair of coordinates (e.g. 'Penistone' -> '53.524744, -1.629434' and vice versa"
	default:
		replyText = "ERROR: UNKNOWN_COMMAND"
	}

	reply := tgbotapi.NewMessage(msg.Chat.ID, replyText)
	bot.Send(reply)
}

// handleMessage processes user queries (addresses or coordinates)
func handleMessage(bot *tgbotapi.BotAPI, msg *tgbotapi.Message, apiKey string) {
	query := msg.Text
	log.Printf("Received query: %s", query)

	geoResponse, err := performGeocodeQuery(query, apiKey)
	if err != nil {
		log.Printf("GEOCODING FAILED: %v", err)
		sendErrorMessage(bot, msg.Chat.ID, "ERROR OCCURRED UPON FETCHING DATA")
		return
	}

	if len(geoResponse.Results) == 0 ||
		geoResponse.Results[0].Formatted == nil ||
		geoResponse.Results[0].Geometry == nil {
		log.Printf("NO RESULTS FOUND FOR THIS QUERY: %s", query)
		sendErrorMessage(bot, msg.Chat.ID, "ERROR: NO RESULTS FOUND FOR THIS QUERY.")
		return
	}

	// Extract data
	firstResult := geoResponse.Results[0]
	formattedAddress := *firstResult.Formatted
	lat := *firstResult.Geometry.Lat
	lng := *firstResult.Geometry.Lng

	// 1. Construct the Google Maps URL using latitude and longitude
	googleMapsURL := fmt.Sprintf("https://www.google.com/maps/search/?api=1&query=%f,%f", lat, lng)

	// 2. Format the reply text, including the Markdown link
	replyText := fmt.Sprintf("Here's what I found for '%s':\n\n *Address:* %s\n *Coordinates:* %f, %f\n\n[View on Google Maps](%s)",
		query, formattedAddress, lat, lng, googleMapsURL)

	// Send the reply
	reply := tgbotapi.NewMessage(msg.Chat.ID, replyText)
	reply.ParseMode = tgbotapi.ModeMarkdown // Crucial for the link to work
	reply.ReplyToMessageID = msg.MessageID
	if _, err := bot.Send(reply); err != nil {
		log.Printf("Error sending message: %v", err)
	}
}

// sendErrorMessage is a helper to send a formatted error message
func sendErrorMessage(bot *tgbotapi.BotAPI, chatID int64, message string) {
	msg := tgbotapi.NewMessage(chatID, message)
	bot.Send(msg)
}

// loadEnv loads environment variables from a .env file. (Unchanged)
func loadEnv() {
	err := godotenv.Load()
	if err != nil {
		log.Println("Note: .env file not found, reading from environment.")
	}
}

// performGeocodeQuery queries the API for either an address or coordinates.
// This function replaces both GetCoordinates and GetAddressFromCoordinates.
func performGeocodeQuery(query string, apiKey string) (*Response, error) {
	// The OpenCage API is smart:
	// - q=Eiffel Tower (Forward Geocoding)
	// - q=48.85, 2.29 (Reverse Geocoding)
	// We only need one function!
	requestURL := fmt.Sprintf("%s?q=%s&key=%s", apiBaseURL, url.QueryEscape(query), apiKey)
	return executeAPIRequest(requestURL)
}

// executeAPIRequest is a helper function to perform the HTTP request and decode the response. (Unchanged)
func executeAPIRequest(requestURL string) (*Response, error) {
	resp, err := http.Get(requestURL)
	if err != nil {
		return nil, fmt.Errorf("failed to execute HTTP request: %w", err)
	}
	defer resp.Body.Close()

	// Check for non-200 status codes
	if resp.StatusCode != http.StatusOK {
		// Use a switch to handle specific common error codes
		switch resp.StatusCode {
		case http.StatusBadRequest: // 400
			return nil, fmt.Errorf("server returned status %d (%s): Bad request. Please check the query format", resp.StatusCode, resp.Status)

		case http.StatusUnauthorized: // 401
			return nil, fmt.Errorf("server returned status %d (%s): Invalid API Key", resp.StatusCode, resp.Status)

		case http.StatusForbidden: // 403
			return nil, fmt.Errorf("server returned status %d (%s): Forbidden", resp.StatusCode, resp.Status)

		case http.StatusNotFound: // 404
			return nil, fmt.Errorf("server returned status %d (%s): API endpoint not found", resp.StatusCode, resp.Status)

		case http.StatusTooManyRequests: // 429
			return nil, fmt.Errorf("server returned status %d (%s): Too many requests. You have exceeded your rate limit", resp.StatusCode, resp.Status)

		case http.StatusInternalServerError: // 500
			return nil, fmt.Errorf("server returned status %d (%s): Internal server error on OpenCage's side", resp.StatusCode, resp.Status)

		case http.StatusServiceUnavailable: // 503
			return nil, fmt.Errorf("server returned status %d (%s): Service unavailable. OpenCage may be temporarily down", resp.StatusCode, resp.Status)

		default:
			// Fallback for other non-200 statuses
			return nil, fmt.Errorf("server returned non-200 status: %d (%s)", resp.StatusCode, resp.Status)
		}
	}

	// Decode the successful response
	var apiResponse Response
	if err := json.NewDecoder(resp.Body).Decode(&apiResponse); err != nil {
		return nil, fmt.Errorf("failed to decode JSON response: %w", err)
	}

	return &apiResponse, nil
}
