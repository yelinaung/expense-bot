package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/shopspring/decimal"
	"gitlab.com/yelinaung/expense-bot/internal/gemini"
	appmodels "gitlab.com/yelinaung/expense-bot/internal/models"

	"gitlab.com/yelinaung/expense-bot/internal/logger"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
)

// buildReceiptConfirmationKeyboard creates the inline keyboard for receipt confirmation.
func buildReceiptConfirmationKeyboard(expenseID int) *models.InlineKeyboardMarkup {
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: "✅ Confirm", CallbackData: fmt.Sprintf("receipt_confirm_%d", expenseID)},
				{Text: "✏️ Edit", CallbackData: fmt.Sprintf("receipt_edit_%d", expenseID)},
				{Text: "❌ Cancel", CallbackData: fmt.Sprintf("receipt_cancel_%d", expenseID)},
			},
		},
	}
}

type receiptOwner struct {
	chatID, userID int64
}

const receiptRetryCallback = "receipt_retry"

type receiptScan struct {
	fileID         string
	errorMessageID int
	retryUntil     time.Time // Set only after the original scan fails.
}

func (b *Bot) handleRetry(ctx context.Context, tgBot *bot.Bot, update *models.Update) {
	b.handleRetryCore(ctx, tgBot, update)
}

func (b *Bot) handleRetryCore(ctx context.Context, tg TelegramAPI, update *models.Update) {
	if update.Message == nil || update.Message.From == nil {
		return
	}
	owner := receiptOwner{update.Message.Chat.ID, update.Message.From.ID}
	scan := b.claimReceiptRetry(owner, 0)
	if scan == nil {
		_, _ = tg.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: owner.chatID,
			Text:   "No failed receipt to retry. Send a receipt photo to scan it.",
		})
		return
	}
	b.processReceipt(ctx, tg, owner, scan)
}

// A button targets one error message. The command targets the latest failure.
func (b *Bot) claimReceiptRetry(owner receiptOwner, messageID int) *receiptScan {
	b.receiptScansMu.Lock()
	defer b.receiptScansMu.Unlock()
	scan := b.receiptScans[owner]
	if scan == nil || !b.now().Before(scan.retryUntil) ||
		(messageID != 0 && messageID != scan.errorMessageID) {
		return nil
	}
	// Consume the only retry before either entry point starts network I/O.
	delete(b.receiptScans, owner)
	return scan
}

// handlePhoto handles photo messages for receipt OCR.
func (b *Bot) handlePhoto(ctx context.Context, tgBot *bot.Bot, update *models.Update) {
	b.handlePhotoCore(ctx, tgBot, update)
}

// handlePhotoCore is the testable implementation of handlePhoto.
func (b *Bot) handlePhotoCore(ctx context.Context, tg TelegramAPI, update *models.Update) {
	if update.Message == nil || update.Message.From == nil || len(update.Message.Photo) == 0 {
		return
	}

	chatID := update.Message.Chat.ID
	userID := update.Message.From.ID

	logger.Log.Info().
		Int64("chat_id", chatID).
		Int64("user_id", userID).
		Int("photo_count", len(update.Message.Photo)).
		Msg("Received photo message")

	if b.geminiClient == nil {
		_, _ = tg.SendMessage(ctx, &bot.SendMessageParams{
			ChatID:    chatID,
			Text:      "📷 Receipt OCR is not configured. Please add expenses manually using /add or send text like <code>5.50 Coffee</code>",
			ParseMode: models.ParseModeHTML,
		})
		return
	}

	largestPhoto := update.Message.Photo[len(update.Message.Photo)-1]

	logger.Log.Debug().
		Int64("chat_id", chatID).
		Int64("user_id", userID).
		Str("file_id", largestPhoto.FileID).
		Int("width", largestPhoto.Width).
		Int("height", largestPhoto.Height).
		Msg("Downloading photo")

	owner := receiptOwner{chatID, userID}
	scan := &receiptScan{fileID: largestPhoto.FileID}
	b.receiptScansMu.Lock()
	if b.receiptScans == nil {
		b.receiptScans = make(map[receiptOwner]*receiptScan)
	}
	b.receiptScans[owner] = scan
	b.receiptScansMu.Unlock()
	b.processReceipt(ctx, tg, owner, scan)
}

func (b *Bot) processReceipt(ctx context.Context, tg TelegramAPI, owner receiptOwner, scan *receiptScan) {
	chatID, userID := owner.chatID, owner.userID
	sendFailure := func(text string) {
		const manual = "<code>/add &lt;amount&gt; &lt;description&gt;</code>"
		if !scan.retryUntil.IsZero() {
			_, _ = tg.SendMessage(ctx, &bot.SendMessageParams{
				ChatID:    chatID,
				Text:      text + " Send a new photo or add manually: " + manual,
				ParseMode: models.ParseModeHTML,
			})
			return
		}
		msg, _ := tg.SendMessage(ctx, &bot.SendMessageParams{
			ChatID:    chatID,
			Text:      text + " You can retry once within 15 minutes. Tap Retry or send /retry.\nOr add manually: " + manual,
			ParseMode: models.ParseModeHTML,
			ReplyMarkup: &models.InlineKeyboardMarkup{
				InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Retry", CallbackData: receiptRetryCallback}}},
			},
		})
		b.receiptScansMu.Lock()
		if msg != nil {
			scan.errorMessageID = msg.ID
		}
		scan.retryUntil = b.now().Add(15 * time.Minute)
		b.receiptScansMu.Unlock()
	}

	const processing = "📷 Processing receipt..."
	if scan.errorMessageID != 0 {
		_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID: chatID, MessageID: scan.errorMessageID, Text: processing,
		})
	} else {
		_, _ = tg.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: processing})
	}

	dlCtx, dlSpan := otel.Tracer("expense-bot/telegram").Start(ctx, "telegram.download_file")
	imageBytes, err := b.downloadFile(dlCtx, tg, scan.fileID)
	if err != nil {
		dlSpan.RecordError(err)
		dlSpan.SetStatus(codes.Error, err.Error())
		dlSpan.End()
		logger.Log.Error().Err(err).
			Int64("chat_id", chatID).
			Int64("user_id", userID).
			Msg("Failed to download photo")
		sendFailure("❌ Failed to download photo.")
		return
	}
	dlSpan.End()

	logger.Log.Info().
		Int64("chat_id", chatID).
		Int64("user_id", userID).
		Int("size_bytes", len(imageBytes)).
		Msg("Photo downloaded successfully")

	receiptData, err := b.geminiClient.ParseReceipt(ctx, imageBytes, "image/jpeg")
	if err != nil {
		logger.Log.Error().Err(err).
			Int64("chat_id", chatID).
			Int64("user_id", userID).
			Msg("Failed to parse receipt")
		sendFailure(receiptParseErrorText(err))
		return
	}

	isPartial := receiptData.IsPartial()

	logger.Log.Info().
		Int64("chat_id", chatID).
		Int64("user_id", userID).
		Str("amount", receiptData.Amount.String()).
		Str("merchant", receiptData.Merchant).
		Str("category", receiptData.SuggestedCategory).
		Float64("confidence", receiptData.Confidence).
		Bool("partial", isPartial).
		Msg("Receipt parsed")

	categories, err := b.getCategoriesWithCache(ctx)
	if err != nil {
		logger.Log.Error().Err(err).Msg("Failed to fetch categories for receipt")
		sendFailure("❌ Failed to fetch categories.")
		return
	}
	categoryID, category := findCategoryByName(categories, receiptData.SuggestedCategory)

	// Use sensible defaults for partial data.
	merchant := receiptData.Merchant
	if merchant == "" {
		merchant = "Unknown merchant"
	}
	amount, currency, description := b.convertExpenseCurrency(
		ctx,
		userID,
		receiptData.Amount,
		receiptData.Currency,
		merchant,
	)

	expense := &appmodels.Expense{
		UserID:        userID,
		Amount:        amount,
		Currency:      currency,
		Description:   description,
		Merchant:      merchant,
		CategoryID:    categoryID,
		Category:      category,
		ReceiptFileID: scan.fileID,
		Status:        appmodels.ExpenseStatusDraft,
	}

	// Never replay a write or clear a newer photo's retry.
	b.receiptScansMu.Lock()
	if b.receiptScans[owner] == scan {
		delete(b.receiptScans, owner)
	}
	b.receiptScansMu.Unlock()
	if err := b.expenseRepo.Create(ctx, expense); err != nil {
		logger.Log.Error().Err(err).Msg("Failed to create draft expense")
		_, _ = tg.SendMessage(ctx, &bot.SendMessageParams{
			ChatID: chatID,
			Text:   failedSaveExpenseMsg,
		})
		return
	}

	text := buildReceiptConfirmationText(expense, receiptData.Date, isPartial)

	keyboard := buildReceiptConfirmationKeyboard(expense.ID)

	msg, err := tg.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: keyboard,
	})
	if err != nil {
		logger.Log.Error().Err(err).Msg("Failed to send receipt confirmation")
		return
	}

	logger.Log.Debug().
		Int64("chat_id", chatID).
		Int("expense_id", expense.ID).
		Int("message_id", msg.ID).
		Bool("partial", isPartial).
		Msg("Receipt confirmation sent with inline keyboard")
}

func receiptParseErrorText(err error) string {
	if errors.Is(err, gemini.ErrParseTimeout) {
		return "⏱️ Receipt processing timed out."
	}
	return "❌ Could not read this receipt."
}

func findCategoryByName(
	categories []appmodels.Category,
	name string,
) (*int, *appmodels.Category) {
	for i := range categories {
		if strings.EqualFold(categories[i].Name, name) {
			return &categories[i].ID, &categories[i]
		}
	}
	return nil, nil
}

func buildReceiptConfirmationText(
	expense *appmodels.Expense,
	receiptDate time.Time,
	isPartial bool,
) string {
	categoryText := categoryUncategorized
	if expense.Category != nil {
		categoryText = escapeHTML(expense.Category.Name)
	}
	dateText := "Unknown"
	if !receiptDate.IsZero() {
		dateText = receiptDate.Format("02 Jan 2006")
	}
	currencySymbol := getCurrencyOrCodeSymbol(expense.Currency)
	if isPartial {
		return fmt.Sprintf(`⚠️ <b>Partial Extraction - Please Verify</b>

💰 Amount: %s%s %s
🏪 Merchant: %s
📅 Date: %s
📁 Category: %s

<i>Some data could not be extracted. Please edit or confirm.</i>`,
			currencySymbol,
			expense.Amount.StringFixed(2),
			expense.Currency,
			escapeHTML(expense.Merchant),
			dateText,
			categoryText)
	}

	return fmt.Sprintf(`📸 <b>Receipt Scanned!</b>

💰 Amount: %s%s %s
🏪 Merchant: %s
📅 Date: %s
📁 Category: %s`,
		currencySymbol,
		expense.Amount.StringFixed(2),
		expense.Currency,
		escapeHTML(expense.Merchant),
		dateText,
		categoryText)
}

// handleReceiptCallback handles receipt confirmation button presses.
func (b *Bot) handleReceiptCallback(ctx context.Context, tgBot *bot.Bot, update *models.Update) {
	b.handleReceiptCallbackCore(ctx, tgBot, update)
}

// handleReceiptCallbackCore is the testable implementation of handleReceiptCallback.
func (b *Bot) handleReceiptCallbackCore(ctx context.Context, tg TelegramAPI, update *models.Update) {
	if update.CallbackQuery == nil || update.CallbackQuery.Message.Message == nil {
		return
	}

	data := update.CallbackQuery.Data
	userID := update.CallbackQuery.From.ID
	chatID := update.CallbackQuery.Message.Message.Chat.ID
	messageID := update.CallbackQuery.Message.Message.ID

	if data == receiptRetryCallback {
		owner := receiptOwner{chatID, userID}
		answer := &bot.AnswerCallbackQueryParams{CallbackQueryID: update.CallbackQuery.ID}
		var scan *receiptScan
		if messageID > 0 {
			scan = b.claimReceiptRetry(owner, messageID)
		}
		if scan == nil {
			answer.Text = "This retry is no longer available to you."
		}
		_, _ = tg.AnswerCallbackQuery(ctx, answer)
		if scan != nil {
			b.processReceipt(ctx, tg, owner, scan)
		}
		return
	}

	logger.Log.Debug().
		Str("callback_data", data).
		Int64("user_id", userID).
		Msg("Processing receipt callback")

	_, _ = tg.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{
		CallbackQueryID: update.CallbackQuery.ID,
	})

	parts := strings.Split(data, "_")
	if len(parts) < 3 {
		logger.Log.Error().Str("data", data).Msg("Invalid callback data format")
		return
	}

	action := parts[1]
	expenseID, err := strconv.Atoi(parts[2])
	if err != nil {
		logger.Log.Error().Err(err).Str("data", data).Msg("Failed to parse expense ID")
		return
	}

	expense, err := b.expenseRepo.GetByID(ctx, expenseID)
	if err != nil {
		logger.Log.Error().Err(err).Int("expense_id", expenseID).Msg("Expense not found")
		_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID:    chatID,
			MessageID: messageID,
			Text:      "❌ This receipt draft is no longer available — it may have expired. Please send the receipt photo again to rescan it.",
		})
		return
	}

	if expense.UserID != userID {
		logger.Log.Warn().Int64("user_id", userID).Int("expense_id", expenseID).Msg("User mismatch")
		return
	}

	switch action {
	case "confirm":
		b.handleConfirmReceiptCore(ctx, tg, chatID, messageID, expense)
	case "cancel":
		b.handleCancelReceiptCore(ctx, tg, chatID, messageID, expense)
	case editAction:
		b.handleEditReceiptCore(ctx, tg, chatID, messageID, expense)
	case "back":
		b.handleBackToReceiptCore(ctx, tg, chatID, messageID, expense)
	}
}

// handleBackToReceiptCore returns to the main receipt confirmation view.
func (b *Bot) handleBackToReceiptCore(
	ctx context.Context,
	tg TelegramAPI,
	chatID int64,
	messageID int,
	expense *appmodels.Expense,
) {
	categoryText := categoryUncategorized
	if expense.Category != nil {
		categoryText = escapeHTML(expense.Category.Name)
	} else if expense.CategoryID != nil {
		cat, err := b.categoryRepo.GetByID(ctx, *expense.CategoryID)
		if err == nil {
			categoryText = escapeHTML(cat.Name)
		}
	}

	text := fmt.Sprintf(`📸 <b>Receipt Scanned!</b>

💰 Amount: %s%s %s
🏪 Merchant: %s
📁 Category: %s`,
		getCurrencyOrCodeSymbol(expense.Currency),
		expense.Amount.StringFixed(2),
		expense.Currency,
		escapeHTML(expense.Merchant),
		categoryText)

	keyboard := buildReceiptConfirmationKeyboard(expense.ID)

	_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:      chatID,
		MessageID:   messageID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: keyboard,
	})
}

// handleConfirmReceiptCore confirms a draft expense.
func (b *Bot) handleConfirmReceiptCore(
	ctx context.Context,
	tg TelegramAPI,
	chatID int64,
	messageID int,
	expense *appmodels.Expense,
) {
	// Mirror parseAmount's positivity invariant: the partial-extraction flow
	// may draft a zero amount when Gemini can't read the total, but a
	// non-positive amount must never be promoted to confirmed. Keep the
	// editable draft (and its inline keyboard) intact by sending a new
	// message rather than replacing the confirmation, so the user can still
	// tap ✏️ Edit → Edit Amount to set the total before confirming.
	if !expense.Amount.GreaterThan(decimal.Zero) {
		_, _ = tg.SendMessage(ctx, &bot.SendMessageParams{
			ChatID:    chatID,
			Text:      "❌ Amount must be greater than zero. Tap ✏️ Edit → Edit Amount to set the total, then confirm.",
			ParseMode: models.ParseModeHTML,
		})
		return
	}
	expense.Status = appmodels.ExpenseStatusConfirmed
	if err := b.expenseRepo.Update(ctx, expense); err != nil {
		logger.Log.Error().Err(err).Int("expense_id", expense.ID).Msg("Failed to confirm expense")
		_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID:    chatID,
			MessageID: messageID,
			Text:      "❌ Failed to confirm expense. Please try again.",
		})
		return
	}

	categoryText := categoryUncategorized
	if expense.Category != nil {
		categoryText = escapeHTML(expense.Category.Name)
	} else if expense.CategoryID != nil {
		cat, err := b.categoryRepo.GetByID(ctx, *expense.CategoryID)
		if err == nil {
			categoryText = escapeHTML(cat.Name)
		}
	}

	currencyCode := expense.Currency
	if currencyCode == "" {
		currencyCode = appmodels.DefaultCurrency
	}
	currencySymbol := getCurrencyOrCodeSymbol(currencyCode)

	text := fmt.Sprintf(`✅ <b>Expense Confirmed!</b>

💰 Amount: %s%s %s
🏪 Merchant: %s
📁 Category: %s
🗓️ Date: %s

Expense #%d has been saved.`,
		currencySymbol,
		expense.Amount.StringFixed(2),
		currencyCode,
		escapeHTML(expense.Merchant),
		categoryText,
		expense.CreatedAt.In(b.displayLocation).Format("02 Jan 2006"),
		expense.UserExpenseNumber)

	logger.Log.Info().
		Int("expense_id", expense.ID).
		Str("amount", expense.Amount.String()).
		Msg("Expense confirmed via callback")

	_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:      chatID,
		MessageID:   messageID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: buildExpenseReflectionKeyboard(expense.ID),
	})
}

// handleCancelReceiptCore cancels and deletes a draft expense.
func (b *Bot) handleCancelReceiptCore(
	ctx context.Context,
	tg TelegramAPI,
	chatID int64,
	messageID int,
	expense *appmodels.Expense,
) {
	// Only delete drafts. After editing a confirmed expense the receipt flow
	// re-shows a Cancel button, but canceling must not delete an already-saved
	// expense.
	if expense.Status != appmodels.ExpenseStatusDraft {
		_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID:    chatID,
			MessageID: messageID,
			Text:      "✅ This expense is already saved and cannot be canceled.",
		})
		return
	}

	if err := b.expenseRepo.Delete(ctx, expense.ID); err != nil {
		logger.Log.Error().Err(err).Int("expense_id", expense.ID).Msg("Failed to delete expense")
		_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
			ChatID:    chatID,
			MessageID: messageID,
			Text:      "❌ Failed to cancel expense. Please try again.",
		})
		return
	}

	logger.Log.Info().
		Int("expense_id", expense.ID).
		Msg("Expense canceled via callback")

	_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:    chatID,
		MessageID: messageID,
		Text:      "🗑️ Receipt scan canceled. The expense was not saved.",
	})
}

// handleEditReceiptCore shows edit options for a draft expense.
func (b *Bot) handleEditReceiptCore(
	ctx context.Context,
	tg TelegramAPI,
	chatID int64,
	messageID int,
	expense *appmodels.Expense,
) {
	keyboard := &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: "💰 Edit Amount", CallbackData: fmt.Sprintf("edit_amount_%d", expense.ID)},
				{Text: "🏪 Edit Merchant", CallbackData: fmt.Sprintf("edit_merchant_%d", expense.ID)},
			},
			{
				{Text: "📁 Edit Category", CallbackData: fmt.Sprintf("edit_category_%d", expense.ID)},
			},
			{
				{Text: "⬅️ Back", CallbackData: fmt.Sprintf("receipt_back_%d", expense.ID)},
			},
		},
	}

	categoryText := categoryUncategorized
	if expense.Category != nil {
		categoryText = escapeHTML(expense.Category.Name)
	} else if expense.CategoryID != nil {
		cat, err := b.categoryRepo.GetByID(ctx, *expense.CategoryID)
		if err == nil {
			categoryText = escapeHTML(cat.Name)
		}
	}

	text := fmt.Sprintf(`✏️ <b>Edit Expense</b>

💰 Amount: %s%s %s
🏪 Merchant: %s
📁 Category: %s

Select what to edit:`,
		getCurrencyOrCodeSymbol(expense.Currency),
		expense.Amount.StringFixed(2),
		expense.Currency,
		escapeHTML(expense.Merchant),
		categoryText)

	_, _ = tg.EditMessageText(ctx, &bot.EditMessageTextParams{
		ChatID:      chatID,
		MessageID:   messageID,
		Text:        text,
		ParseMode:   models.ParseModeHTML,
		ReplyMarkup: keyboard,
	})
}
