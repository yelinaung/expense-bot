// Package bot provides the Telegram bot initialization and handlers.
package bot

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	tgmodels "github.com/go-telegram/bot/models"
	"gitlab.com/yelinaung/expense-bot/internal/config"
	"gitlab.com/yelinaung/expense-bot/internal/database"
	"gitlab.com/yelinaung/expense-bot/internal/exchange"
	"gitlab.com/yelinaung/expense-bot/internal/gemini"
	"gitlab.com/yelinaung/expense-bot/internal/logger"
	"gitlab.com/yelinaung/expense-bot/internal/models"
	"gitlab.com/yelinaung/expense-bot/internal/repository"
	"gitlab.com/yelinaung/expense-bot/internal/telemetry"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	otelmetric "go.opentelemetry.io/otel/metric"
)

const maxDownloadBytes = 10 << 20

// pendingEdit represents a pending edit operation waiting for user input.
type pendingEdit struct {
	ExpenseID int
	EditType  string // "amount" or "category"
	MessageID int    // Message ID to edit after update.
}

// Bot wraps the Telegram bot with application dependencies.
type Bot struct {
	bot              *bot.Bot
	cfg              *config.Config
	db               database.PGXDB
	userRepo         *repository.UserRepository
	categoryRepo     *repository.CategoryRepository
	expenseRepo      *repository.ExpenseRepository
	tagRepo          *repository.TagRepository
	approvedUserRepo *repository.ApprovedUserRepository
	bindingRepo      *repository.SuperadminBindingRepository
	geminiClient     *gemini.Client

	messageSender   TelegramAPI
	exchangeService exchange.Converter
	displayLocation *time.Location
	nowFunc         func() time.Time

	pendingEdits   map[int64]*pendingEdit // key is chatID
	pendingEditsMu sync.RWMutex

	receiptScans   map[receiptOwner]*receiptScan
	receiptScansMu sync.Mutex

	// Category cache to reduce database queries.
	categoryCache       []models.Category
	categoryCacheExpiry time.Time
	categoryCacheMu     sync.RWMutex

	// OTel instrumentation (nil when disabled).
	metrics    *telemetry.BotMetrics
	httpClient *http.Client
}

// New creates a new Bot instance.
func New(ctx context.Context, cfg *config.Config, db database.PGXDB) (*Bot, error) {
	bindingRepo := loadSuperadminBindings(ctx, cfg, db)
	transport, metrics := newOTelInstrumentation(cfg)

	b := &Bot{
		cfg:              cfg,
		db:               db,
		userRepo:         repository.NewUserRepository(db),
		categoryRepo:     repository.NewCategoryRepository(db),
		expenseRepo:      repository.NewExpenseRepository(db),
		tagRepo:          repository.NewTagRepository(db),
		approvedUserRepo: repository.NewApprovedUserRepository(db),
		bindingRepo:      bindingRepo,
		pendingEdits:     make(map[int64]*pendingEdit),
		exchangeService:  newExchangeService(cfg, transport, cacheMetricsFrom(metrics)),
		httpClient:       newFileDownloadClient(cfg),
		metrics:          metrics,
		geminiClient:     initGeminiClient(ctx, cfg.GeminiAPIKey),
	}

	middlewares := buildMiddlewares(b.whitelistMiddleware, b.metrics)

	opts := []bot.Option{
		bot.WithMiddlewares(middlewares...),
		bot.WithDefaultHandler(b.defaultHandler),
	}
	if cfg.OTelEnabled {
		// Instrument the bot library's HTTP client so every Telegram API call
		// (sends, edits, getFile) emits a client span. telegramPollTimeout
		// matches the library default so long-poll behavior is unchanged.
		opts = append(opts, bot.WithHTTPClient(telegramPollTimeout, telemetry.TelegramHTTPClient(telegramPollTimeout)))
	}

	telegramBot, err := bot.New(cfg.TelegramBotToken, opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to create bot: %w", err)
	}

	b.bot = telegramBot
	b.messageSender = telegramBot
	b.displayLocation = loadDisplayLocation(cfg.ReminderTimezone)
	b.nowFunc = time.Now

	b.registerHandlers()

	return b, nil
}

// loadSuperadminBindings loads persisted username→user_id bindings from the
// database and applies them to the config. Returns the binding repository.
func loadSuperadminBindings(ctx context.Context, cfg *config.Config, db database.PGXDB) *repository.SuperadminBindingRepository {
	bindingRepo := repository.NewSuperadminBindingRepository(db)
	bindings, err := bindingRepo.LoadAll(ctx)
	if err != nil {
		logger.Log.Warn().Err(err).Msg("Failed to load superadmin bindings from DB")
		return bindingRepo
	}

	if len(bindings) == 0 {
		return bindingRepo
	}

	configBindings := make([]config.SuperadminBinding, len(bindings))
	for i, b := range bindings {
		configBindings[i] = config.SuperadminBinding{
			Username: b.Username,
			UserID:   b.UserID,
		}
	}
	cfg.LoadSuperadminBindings(configBindings)
	logger.Log.Info().Int("count", len(bindings)).Msg("Loaded superadmin bindings from DB")

	return bindingRepo
}

// newFileDownloadClient returns the HTTP client used to download Telegram files
// (receipt photos, voice notes). Telegram file URLs embed the bot token, so the
// client must not use otelhttp, which records the full request URL (and thus the
// token) in span attributes. When OTel is enabled it uses a token-safe transport
// that records only the response status; otherwise a plain client is used.
func newFileDownloadClient(cfg *config.Config) *http.Client {
	const timeout = 30 * time.Second
	if cfg.OTelEnabled {
		return telemetry.TelegramFileHTTPClient(timeout)
	}
	return &http.Client{Timeout: timeout}
}

// newOTelInstrumentation returns the HTTP transport and bot metrics when OTel
// is enabled. When disabled both are safe defaults (DefaultTransport, nil).
func newOTelInstrumentation(cfg *config.Config) (http.RoundTripper, *telemetry.BotMetrics) {
	if !cfg.OTelEnabled {
		return http.DefaultTransport, nil
	}

	transport := telemetry.InstrumentedTransport(nil)

	metrics, err := telemetry.NewBotMetrics()
	if err != nil {
		logger.Log.Warn().Err(err).Msg("Failed to create OTel metrics, continuing without metrics")
		return transport, nil
	}

	return transport, metrics
}

// cacheMetricsFrom builds exchange CacheMetrics from BotMetrics.
// Returns nil when metrics are disabled.
func cacheMetricsFrom(metrics *telemetry.BotMetrics) *exchange.CacheMetrics {
	if metrics == nil {
		return nil
	}
	return &exchange.CacheMetrics{
		Hits:   metrics.CacheHits,
		Misses: metrics.CacheMisses,
	}
}

// initGeminiClient creates a Gemini client when an API key is provided.
// Returns nil if the key is empty or client creation fails.
func initGeminiClient(ctx context.Context, apiKey string) *gemini.Client {
	if apiKey == "" {
		return nil
	}
	client, err := gemini.NewClient(ctx, apiKey)
	if err != nil {
		logger.Log.Warn().Err(err).Msg("Failed to create Gemini client, receipt OCR disabled")
		return nil
	}
	logger.Log.Info().Msg("Gemini client initialized for receipt OCR")
	return client
}

// registeredCommands is the set of command tokens the bot registers handlers
// for. It bounds telemetry span-name cardinality: any "/..." command not in
// this set is reported as "telegram.command unknown" rather than by the raw,
// user-supplied token. Keep in sync with registerHandlers.
var registeredCommands = []string{
	"/start", "/help", "/categories", "/add", "/retry", "/list", "/review", "/habit",
	"/today", "/week", "/category", "/report", "/chart", "/addcategory",
	"/renamecategory", "/deletecategory", "/edit", "/delete", "/setcurrency",
	"/currency", "/settimezone", "/timezone", "/untag", "/tags", "/tag",
	"/approve", "/revoke", "/users",
}

// buildMiddlewares assembles the bot middleware chain as [whitelist, tracing]
// so the whitelist (auth) runs first and blocked updates never open a span.
func buildMiddlewares(whitelist bot.Middleware, metrics *telemetry.BotMetrics) []bot.Middleware {
	if metrics != nil {
		return []bot.Middleware{whitelist, telemetry.TracingMiddleware(metrics, registeredCommands...)}
	}
	return []bot.Middleware{whitelist}
}

// loadDisplayLocation parses the timezone name and falls back to UTC.
func loadDisplayLocation(timezone string) *time.Location {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// now returns the current time and allows tests to inject a deterministic clock.
func (b *Bot) now() time.Time {
	if b.nowFunc != nil {
		return b.nowFunc()
	}

	return time.Now()
}

func newExchangeService(cfg *config.Config, transport http.RoundTripper, cacheMetrics *exchange.CacheMetrics) exchange.Converter {
	client := exchange.NewFrankfurterClient(cfg.ExchangeRateBaseURL, cfg.ExchangeRateTimeout, transport)
	return exchange.NewCachedService(client, cfg.ExchangeRateCacheTTL, cacheMetrics)
}

const (
	// DraftExpirationTimeout is the default duration after which unconfirmed draft
	// expenses are deleted. Overridable via the DRAFT_EXPIRATION env var.
	DraftExpirationTimeout = 24 * time.Hour
	// DraftCleanupInterval is how often the cleanup goroutine runs.
	DraftCleanupInterval = 5 * time.Minute
	// CategoryCacheTTL is how long category cache remains valid.
	CategoryCacheTTL = 5 * time.Minute
	// telegramPollTimeout matches the go-telegram bot library default poll
	// timeout; passed to WithHTTPClient so long-poll behavior is unchanged.
	telegramPollTimeout = time.Minute
)

// Start begins polling for updates.
func (b *Bot) Start(ctx context.Context) {
	// Clear any existing webhook/polling sessions to avoid conflicts.
	// This helps when restarting or during rolling deploys.
	_, err := b.bot.DeleteWebhook(ctx, &bot.DeleteWebhookParams{
		DropPendingUpdates: false,
	})
	if err != nil {
		logger.Log.Warn().Err(err).Msg("Failed to clear webhook (may be expected)")
	}

	b.registerCommands(ctx)
	b.cleanupExpiredDrafts(ctx)

	go b.startDraftCleanupLoop(ctx)
	go b.startDailyReminderLoop(ctx)
	go b.startWeeklyReportLoop(ctx)

	logger.Log.Info().Msg("Bot started polling")
	b.bot.Start(ctx)
}

// registerCommands registers bot commands with Telegram so they appear in the menu.
func (b *Bot) registerCommands(ctx context.Context) {
	commands := []tgmodels.BotCommand{
		{Command: "add", Description: "Add an expense"},
		{Command: "retry", Description: "Retry your last failed receipt scan"},
		{Command: "list", Description: "Show recent expenses"},
		{Command: "review", Description: "Review recent spending"},
		{Command: "habit", Description: "Show spending reflection summary"},
		{Command: "today", Description: "Show today's expenses"},
		{Command: "week", Description: "Show this week's expenses"},
		{Command: "category", Description: "Filter expenses by category"},
		{Command: "report", Description: "Generate CSV report (week/month)"},
		{Command: "chart", Description: "Generate expense chart (week/month)"},
		{Command: "categories", Description: "List all categories"},
		{Command: "addcategory", Description: "Create a new category"},
		{Command: "renamecategory", Description: "Rename a category"},
		{Command: "deletecategory", Description: "Delete a category"},
		{Command: editAction, Description: "Edit an expense"},
		{Command: "delete", Description: "Delete an expense"},
		{Command: "currency", Description: "Show your default currency"},
		{Command: "setcurrency", Description: "Set default currency (e.g. USD, EUR)"},
		{Command: "timezone", Description: "Show your timezone"},
		{Command: "settimezone", Description: "Set your timezone (e.g. Asia/Tokyo)"},
		{Command: "tag", Description: "Add tags to an expense"},
		{Command: "untag", Description: "Remove a tag from an expense"},
		{Command: "tags", Description: "List all tags or filter by tag"},
		{Command: "help", Description: "Show all available commands"},
	}

	_, err := b.bot.SetMyCommands(ctx, &bot.SetMyCommandsParams{
		Commands: commands,
	})
	if err != nil {
		logger.Log.Warn().Err(err).Msg("Failed to register bot commands")
		return
	}
	logger.Log.Info().Int("count", len(commands)).Msg("Bot commands registered")
}

// draftExpiration returns the configured draft retention, falling back to the
// default when unset (e.g. tests that construct a Bot without full config).
func (b *Bot) draftExpiration() time.Duration {
	if b.cfg != nil && b.cfg.DraftExpiration > 0 {
		return b.cfg.DraftExpiration
	}
	return DraftExpirationTimeout
}

// cleanupExpiredDrafts removes draft expenses older than the configured retention.
func (b *Bot) cleanupExpiredDrafts(ctx context.Context) {
	ctx, span := otel.Tracer("expense-bot/background").Start(ctx, "background.draft_cleanup")
	defer span.End()
	start := time.Now()
	count, err := b.expenseRepo.DeleteExpiredDrafts(ctx, b.draftExpiration())
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		logger.Log.Error().Err(err).Msg("Failed to cleanup expired drafts")
		if b.metrics != nil {
			b.metrics.BackgroundJobRuns.Add(ctx, 1, otelmetric.WithAttributes(attribute.String("job", "draft_cleanup"), attribute.String("status", "error")))
			b.metrics.BackgroundJobDuration.Record(ctx, time.Since(start).Seconds(), otelmetric.WithAttributes(attribute.String("job", "draft_cleanup")))
		}
		return
	}
	span.SetAttributes(attribute.Int("drafts_cleaned", count))
	if count > 0 {
		logger.Log.Info().Int("count", count).Msg("Cleaned up expired draft expenses")
		if b.metrics != nil {
			b.metrics.DraftsCleaned.Add(ctx, int64(count))
		}
	}
	if b.metrics != nil {
		b.metrics.BackgroundJobRuns.Add(ctx, 1, otelmetric.WithAttributes(attribute.String("job", "draft_cleanup"), attribute.String("status", "ok")))
		b.metrics.BackgroundJobDuration.Record(ctx, time.Since(start).Seconds(), otelmetric.WithAttributes(attribute.String("job", "draft_cleanup")))
	}
}

// startDraftCleanupLoop runs periodic cleanup of expired draft expenses.
func (b *Bot) startDraftCleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(DraftCleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			logger.Log.Info().Msg("Draft cleanup loop stopped")
			return
		case <-ticker.C:
			b.receiptScansMu.Lock()
			now := b.now()
			for owner, scan := range b.receiptScans {
				if !scan.retryUntil.IsZero() && !now.Before(scan.retryUntil) {
					delete(b.receiptScans, owner)
				}
			}
			b.receiptScansMu.Unlock()
			b.cleanupExpiredDrafts(ctx)
		}
	}
}

// registerHandlers sets up command handlers.
func (b *Bot) registerHandlers() {
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/start", bot.MatchTypePrefix, b.handleStart)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/help", bot.MatchTypePrefix, b.handleHelp)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/categories", bot.MatchTypePrefix, b.handleCategories)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/add", bot.MatchTypePrefix, b.handleAdd)
	b.bot.RegisterHandlerRegexp(bot.HandlerTypeMessageText, regexp.MustCompile(`^/retry(@\w+)?\s*$`), b.handleRetry)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/list", bot.MatchTypePrefix, b.handleList)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/review", bot.MatchTypePrefix, b.handleReview)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/habit", bot.MatchTypePrefix, b.handleHabit)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/today", bot.MatchTypePrefix, b.handleToday)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/week", bot.MatchTypePrefix, b.handleWeek)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/category", bot.MatchTypePrefix, b.handleCategory)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/report", bot.MatchTypePrefix, b.handleReport)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/chart", bot.MatchTypePrefix, b.handleChart)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/addcategory", bot.MatchTypePrefix, b.handleAddCategory)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/renamecategory", bot.MatchTypePrefix, b.handleRenameCategory)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/deletecategory", bot.MatchTypePrefix, b.handleDeleteCategory)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/edit", bot.MatchTypePrefix, b.handleEdit)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/delete", bot.MatchTypePrefix, b.handleDelete)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/setcurrency", bot.MatchTypePrefix, b.handleSetCurrency)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/currency", bot.MatchTypePrefix, b.handleShowCurrency)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/settimezone", bot.MatchTypePrefix, b.handleSetTimezone)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/timezone", bot.MatchTypePrefix, b.handleShowTimezone)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/untag", bot.MatchTypePrefix, b.handleUntag)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/tags", bot.MatchTypePrefix, b.handleTags)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/tag", bot.MatchTypePrefix, b.handleTag)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/approve", bot.MatchTypePrefix, b.handleApprove)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/revoke", bot.MatchTypePrefix, b.handleRevoke)
	b.bot.RegisterHandler(bot.HandlerTypeMessageText, "/users", bot.MatchTypePrefix, b.handleUsers)

	// Callback query handlers for receipt confirmation flow.
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "receipt_", bot.MatchTypePrefix, b.handleReceiptCallback)
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "edit_", bot.MatchTypePrefix, b.handleEditCallback)
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "set_category_", bot.MatchTypePrefix, b.handleSetCategoryCallback)
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "cancel_edit_", bot.MatchTypePrefix, b.handleCancelEditCallback)
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "create_category_", bot.MatchTypePrefix, b.handleCreateCategoryCallback)

	// Callback query handlers for inline expense actions.
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "edit_expense_", bot.MatchTypePrefix, b.handleExpenseActionCallback)
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "delete_expense_", bot.MatchTypePrefix, b.handleExpenseActionCallback)
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "confirm_delete_", bot.MatchTypePrefix, b.handleConfirmDeleteCallback)
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "back_to_expense_", bot.MatchTypePrefix, b.handleBackToExpenseCallback)
	b.bot.RegisterHandler(bot.HandlerTypeCallbackQueryData, "review_", bot.MatchTypePrefix, b.handleReviewCallback)
}

// isAuthorized checks if a user is a superadmin or a DB-approved user.
// Returns false on DB errors (fail closed).
func (b *Bot) isAuthorized(ctx context.Context, userID int64, username string) bool {
	isSuperAdmin, newBinding := b.cfg.CheckSuperAdmin(userID, username)
	if isSuperAdmin {
		if newBinding != nil {
			// Capture synchronously whether the bound user_id is already
			// env-listed, so the async goroutine does not read the config
			// slice and so the log message matches the binding's origin:
			// a binding created on the env-ID path means the user_id is
			// already in WHITELISTED_USER_IDS, so the bootstrap advice
			// ("consider adding user_id to WHITELISTED_USER_IDS") does
			// not apply and would be misleading.
			envListed := slices.Contains(b.cfg.WhitelistedUserIDs, newBinding.UserID)
			saveCtx := context.WithoutCancel(ctx)
			go func() {
				if err := b.bindingRepo.Save(saveCtx, newBinding.Username, newBinding.UserID); err != nil {
					logger.Log.Error().Err(err).
						Str("username", newBinding.Username).
						Int64("user_id", newBinding.UserID).
						Msg("Failed to persist superadmin binding")
				} else if envListed {
					logger.Log.Info().
						Str("username", newBinding.Username).
						Int64("user_id", newBinding.UserID).
						Msg("Locked whitelisted username to env-listed superadmin user_id")
				} else {
					logger.Log.Info().
						Str("username", newBinding.Username).
						Int64("user_id", newBinding.UserID).
						Msg("Persisted superadmin binding; consider adding user_id to WHITELISTED_USER_IDS")
				}
			}()
		}
		return true
	}

	approved, _, err := b.approvedUserRepo.IsApproved(ctx, userID, username)
	if err != nil {
		logger.Log.Error().Err(err).
			Int64("user_id", userID).
			Msg("Failed to check approved status, denying access")
		return false
	}

	return approved
}

// whitelistMiddleware checks chat allowlist and user authorization before processing.
func (b *Bot) whitelistMiddleware(next bot.HandlerFunc) bot.HandlerFunc {
	return func(ctx context.Context, tgBot *bot.Bot, update *tgmodels.Update) {
		chatID := extractChatID(update)
		if b.blockDisallowedChat(ctx, tgBot, chatID) {
			return
		}

		userID := extractUserID(update)
		if userID == 0 {
			return
		}

		username := extractUsername(update)
		logUserAction(userID, username, update)

		if b.blockUnauthorizedUser(ctx, tgBot, chatID, userID, username) {
			return
		}

		if err := b.ensureUserRegistered(ctx, update); err != nil {
			logger.Log.Error().
				Int64("user_id", userID).
				Err(err).
				Msg("Failed to register user")
		}

		next(ctx, tgBot, update)
	}
}

func (b *Bot) blockDisallowedChat(ctx context.Context, tgBot *bot.Bot, chatID int64) bool {
	if chatID == 0 || b.isChatAllowed(chatID) {
		return false
	}

	logger.Log.Warn().
		Int64("chat_id", chatID).
		Msg("Blocked message from disallowed chat")
	if tgBot != nil {
		_, _ = tgBot.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: chatID,
			Text:   "⛔ Sorry, this bot is not enabled in this chat.",
		})
	}
	return true
}

func (b *Bot) blockUnauthorizedUser(
	ctx context.Context,
	tgBot *bot.Bot,
	chatID, userID int64,
	username string,
) bool {
	if b.isAuthorized(ctx, userID, username) {
		return false
	}

	logger.Log.Warn().
		Int64("user_id", userID).
		Str("username", username).
		Msg("Blocked non-whitelisted user")
	if chatID != 0 && tgBot != nil {
		_, _ = tgBot.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: chatID,
			Text:   "⛔ Sorry, you are not authorized to use this bot.",
		})
	}
	return true
}

func (b *Bot) isChatAllowed(chatID int64) bool {
	if len(b.cfg.AllowedChatIDs) == 0 {
		return true
	}
	return slices.Contains(b.cfg.AllowedChatIDs, chatID)
}

// logUserAction logs the user's input/action.
// Set log_level=debug for it to show up.
func logUserAction(userID int64, username string, update *tgmodels.Update) {
	switch {
	case update.Message != nil:
		msg := update.Message
		event := logger.Log.Debug().
			Int64("user_id", userID).
			Str("username", username).
			Int64("chat_id", msg.Chat.ID)

		if msg.Text != "" {
			event = event.Str("text", logger.SanitizeText(msg.Text))
		}
		if len(msg.Photo) > 0 {
			event = event.Str("type", "photo")
		}
		if msg.Document != nil {
			event = event.Str("type", "document").Str("filename", msg.Document.FileName)
		}
		if msg.Voice != nil {
			event = event.Str("type", "voice").Int("duration", msg.Voice.Duration)
		}

		event.Msg("User input")

	case update.CallbackQuery != nil:
		logger.Log.Debug().
			Int64("user_id", userID).
			Str("username", username).
			Str("data", update.CallbackQuery.Data).
			Msg("Callback query")

	case update.EditedMessage != nil:
		logger.Log.Debug().
			Int64("user_id", userID).
			Str("username", username).
			Str("text", logger.SanitizeText(update.EditedMessage.Text)).
			Msg("Edited message")
	}
}

// extractUsername gets the username from the update.
func extractUsername(update *tgmodels.Update) string {
	if update.Message != nil && update.Message.From != nil {
		return update.Message.From.Username
	}
	if update.CallbackQuery != nil {
		return update.CallbackQuery.From.Username
	}
	if update.EditedMessage != nil && update.EditedMessage.From != nil {
		return update.EditedMessage.From.Username
	}
	return ""
}

// ensureUserRegistered creates or updates the user record.
func (b *Bot) ensureUserRegistered(ctx context.Context, update *tgmodels.Update) error {
	var user *models.User

	if update.Message != nil && update.Message.From != nil {
		from := update.Message.From
		user = &models.User{
			ID:        from.ID,
			Username:  from.Username,
			FirstName: from.FirstName,
			LastName:  from.LastName,
		}
	} else if update.CallbackQuery != nil {
		from := update.CallbackQuery.From
		user = &models.User{
			ID:        from.ID,
			Username:  from.Username,
			FirstName: from.FirstName,
			LastName:  from.LastName,
		}
	}

	if user == nil {
		return nil
	}

	if err := b.userRepo.UpsertUser(ctx, user); err != nil {
		return fmt.Errorf("failed to upsert user: %w", err)
	}
	return nil
}

// extractUserID gets the user ID from various update types.
func extractUserID(update *tgmodels.Update) int64 {
	if update.Message != nil && update.Message.From != nil {
		return update.Message.From.ID
	}
	if update.CallbackQuery != nil {
		return update.CallbackQuery.From.ID
	}
	if update.EditedMessage != nil && update.EditedMessage.From != nil {
		return update.EditedMessage.From.ID
	}
	return 0
}

// extractChatID gets the chat ID from various update types.
func extractChatID(update *tgmodels.Update) int64 {
	if update.Message != nil {
		return update.Message.Chat.ID
	}
	if update.CallbackQuery != nil && update.CallbackQuery.Message.Message != nil {
		return update.CallbackQuery.Message.Message.Chat.ID
	}
	if update.EditedMessage != nil {
		return update.EditedMessage.Chat.ID
	}
	return 0
}

// defaultHandler handles unrecognized messages, attempting free-text expense parsing.
func (b *Bot) defaultHandler(ctx context.Context, tgBot *bot.Bot, update *tgmodels.Update) {
	if update.Message == nil {
		return
	}

	chatID := update.Message.Chat.ID

	logger.Log.Debug().
		Int64("chat_id", chatID).
		Str("text", logger.SanitizeText(update.Message.Text)).
		Msg("Default handler triggered")

	if update.Message.Voice != nil {
		b.handleVoice(ctx, tgBot, update)
		return
	}

	if len(update.Message.Photo) > 0 {
		b.handlePhoto(ctx, tgBot, update)
		return
	}

	// Check for pending edit operations first.
	if b.handlePendingEdit(ctx, tgBot, update) {
		return
	}

	if b.handleFreeTextExpense(ctx, tgBot, update) {
		return
	}

	_, err := tgBot.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:    chatID,
		Text:      "I didn't understand that. Use /help to see available commands, or send an expense like <code>5.50 Coffee</code>",
		ParseMode: tgmodels.ParseModeHTML,
	})
	if err != nil {
		logger.Log.Error().Err(err).Msg("Failed to send default response")
	}
}

// downloadFile downloads a file from Telegram servers.
func (b *Bot) downloadFile(ctx context.Context, tg TelegramAPI, fileID string) ([]byte, error) {
	file, err := tg.GetFile(ctx, &bot.GetFileParams{
		FileID: fileID,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get file info: %w", err)
	}

	downloadURL := tg.FileDownloadLink(file)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create download request: %w", err)
	}

	client := b.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req) // #nosec G704 -- URL comes from Telegram's FileDownloadLink API, not user input.
	if err != nil {
		return nil, fmt.Errorf("failed to download file: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed with status: %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxDownloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("failed to read file data: %w", err)
	}
	if len(data) > maxDownloadBytes {
		return nil, fmt.Errorf("downloaded file exceeds size limit (%d bytes)", maxDownloadBytes)
	}

	return data, nil
}

// getCategoriesWithCache returns categories from cache if valid, otherwise fetches from DB.
func (b *Bot) getCategoriesWithCache(ctx context.Context) ([]models.Category, error) {
	// Try reading from cache first.
	b.categoryCacheMu.RLock()
	if b.now().Before(b.categoryCacheExpiry) && b.categoryCache != nil {
		categories := b.categoryCache
		b.categoryCacheMu.RUnlock()
		logger.Log.Debug().Msg("Categories served from cache")
		if b.metrics != nil {
			b.metrics.CacheHits.Add(ctx, 1, otelmetric.WithAttributes(attribute.String("cache", "categories")))
		}
		return categories, nil
	}
	b.categoryCacheMu.RUnlock()

	// Cache miss or expired, fetch from database.
	b.categoryCacheMu.Lock()
	defer b.categoryCacheMu.Unlock()

	// Double-check after acquiring write lock (another goroutine might have updated it).
	if b.now().Before(b.categoryCacheExpiry) && b.categoryCache != nil {
		logger.Log.Debug().Msg("Categories served from cache after lock")
		if b.metrics != nil {
			b.metrics.CacheHits.Add(ctx, 1, otelmetric.WithAttributes(attribute.String("cache", "categories")))
		}
		return b.categoryCache, nil
	}

	if b.metrics != nil {
		b.metrics.CacheMisses.Add(ctx, 1, otelmetric.WithAttributes(attribute.String("cache", "categories")))
	}

	categories, err := b.categoryRepo.GetAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch categories: %w", err)
	}

	// Update cache.
	b.categoryCache = categories
	b.categoryCacheExpiry = b.now().Add(CategoryCacheTTL)
	logger.Log.Debug().Int("count", len(categories)).Msg("Categories cached")

	return categories, nil
}

// invalidateCategoryCache clears the category cache, forcing a refresh on next access.
func (b *Bot) invalidateCategoryCache() {
	b.categoryCacheMu.Lock()
	defer b.categoryCacheMu.Unlock()
	b.categoryCache = nil
	b.categoryCacheExpiry = time.Time{}
	logger.Log.Debug().Msg("Category cache invalidated")
}
