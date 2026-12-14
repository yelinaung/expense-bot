package bot

import (
	"context"
	"strconv"
	"testing"

	"github.com/go-telegram/bot/models"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gitlab.com/yelinaung/expense-bot/internal/bot/mocks"
	appmodels "gitlab.com/yelinaung/expense-bot/internal/models"
)

func TestHandleEditCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(910001)
	chatID := int64(910001)

	require.NoError(t, b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "editcore",
		FirstName: "EditCore",
	}))

	t.Run("invalid command format returns usage", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := mocks.CommandUpdate(chatID, userID, testEditCommand)
		b.handleEditCore(ctx, mockBot, update)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, testTagUsageText)
	})

	t.Run("expense not found returns not found", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := mocks.CommandUpdate(chatID, userID, testEditCommandPrefix+"9999 1.00 coffee")
		b.handleEditCore(ctx, mockBot, update)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, testNotFoundText)
	})

	t.Run("updates expense successfully", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      decimal.RequireFromString("10.00"),
			Currency:    "SGD",
			Description: "before",
			Merchant:    "before",
			Status:      appmodels.ExpenseStatusConfirmed,
		}
		require.NoError(t, b.expenseRepo.Create(ctx, expense))

		cmd := testEditCommandPrefix + strconv.FormatInt(expense.UserExpenseNumber, 10) + " 20.50 after"
		update := mocks.CommandUpdate(chatID, userID, cmd)
		b.handleEditCore(ctx, mockBot, update)

		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, "Expense Updated")
		require.Contains(t, mockBot.LastSentMessage().Text, "S$20.50 SGD")

		updated, err := b.expenseRepo.GetByID(ctx, expense.ID)
		require.NoError(t, err)
		require.Equal(t, "20.50", updated.Amount.StringFixed(2))
		require.Equal(t, "after", updated.Description)
		require.Equal(t, "before", updated.Merchant,
			"editing the description via /edit must not clobber the merchant name")
	})

	t.Run("invalid edit values return format error", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      decimal.RequireFromString("8.00"),
			Currency:    "SGD",
			Description: "value",
			Merchant:    "value",
			Status:      appmodels.ExpenseStatusConfirmed,
		}
		require.NoError(t, b.expenseRepo.Create(ctx, expense))

		cmd := testEditCommandPrefix + strconv.FormatInt(expense.UserExpenseNumber, 10) + " not-a-valid-input"
		update := &models.Update{
			Message: &models.Message{
				Chat: models.Chat{ID: chatID},
				From: &models.User{ID: userID},
				Text: cmd,
			},
		}
		b.handleEditCore(ctx, mockBot, update)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, "Invalid format")
	})
}

func TestHandleDeleteCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(910101)
	chatID := int64(910101)

	require.NoError(t, b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "deletecore",
		FirstName: "DeleteCore",
	}))

	t.Run("usage when no args", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := mocks.CommandUpdate(chatID, userID, testDeleteCommand)
		b.handleDeleteCore(ctx, mockBot, update)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, "Usage")
	})

	t.Run("invalid id", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := mocks.CommandUpdate(chatID, userID, withCommandArg(testDeleteCommand, "abc"))
		b.handleDeleteCore(ctx, mockBot, update)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, "Invalid expense ID")
	})

	t.Run(testNotFoundText, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := mocks.CommandUpdate(chatID, userID, withCommandArg(testDeleteCommand, "99999"))
		b.handleDeleteCore(ctx, mockBot, update)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, testNotFoundText)
	})

	t.Run("deletes successfully", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      decimal.RequireFromString("11.00"),
			Currency:    "SGD",
			Description: "delete me",
			Status:      appmodels.ExpenseStatusConfirmed,
		}
		require.NoError(t, b.expenseRepo.Create(ctx, expense))

		cmd := withCommandArg(testDeleteCommand, strconv.FormatInt(expense.UserExpenseNumber, 10))
		update := mocks.CommandUpdate(chatID, userID, cmd)
		b.handleDeleteCore(ctx, mockBot, update)

		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, "deleted")
		_, err := b.expenseRepo.GetByID(ctx, expense.ID)
		require.Error(t, err)
	})
}
