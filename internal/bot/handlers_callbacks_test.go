package bot

import (
	"context"
	"fmt"
	"testing"

	"github.com/go-telegram/bot/models"
	"github.com/stretchr/testify/require"
	"gitlab.com/yelinaung/expense-bot/internal/bot/mocks"
	appmodels "gitlab.com/yelinaung/expense-bot/internal/models"
)

const (
	callbackIDHandlers              = "callback123"
	nilCallbackQueryReturnsEarlyCBT = "nil callback query returns early"
	storesPendingEditPromptCBT      = "stores pending edit and shows prompt"
	expenseNotFoundShowsErrorCBT    = "expense not found shows error"
	expenseNotFoundTextCBT          = "Expense not found"
	oldMerchantTextCBT              = "Old Merchant"
	newRestaurantTextCBT            = "New Restaurant"
	amountTypeCBT                   = "amount"
	merchantTypeCBT                 = "merchant"
	descriptionTypeCBT              = "desc"
	categoryTypeCBT                 = "category"
	otherFirstNameCBT               = "Other"
	amount25CBT                     = "25.00"
	amount15CBT                     = "15.00"
	amount10CBT                     = "10.00"
	amount20CBT                     = "20.00"
	myNewCategoryCBT                = "MyNewCategory"
	newMerchantCBT                  = "New Merchant"
	cannotBeEmptyCBT                = "cannot be empty"
	selectCategoryTextCBT           = "Select Category"
	editAmountTextCBT               = "Edit Amount"
	clearTestTextCBT                = "Clear Test"
	userMismatchReturnsSilentlyCBT  = "user mismatch returns silently"
	editAmountCallbackFmtCBT        = "edit_amount_%d"
	createNewCategoryTextCBT        = "Create New Category"
	oldNameTextCBT                  = "Old Name"
)

func TestHandleEditCallbackCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500001)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "editcallbackuser",
		FirstName: "Edit",
	})
	require.NoError(t, err)

	t.Run(nilCallbackQueryReturnsEarlyCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := &models.Update{CallbackQuery: nil}
		b.handleEditCallbackCore(ctx, mockBot, update)
		require.Empty(t, mockBot.AnsweredCallbacks)
	})

	t.Run("invalid data format returns early", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   callbackIDHandlers,
				From: models.User{ID: userID},
				Data: "edit",
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   100,
						Chat: models.Chat{ID: 12345},
					},
				},
			},
		}
		b.handleEditCallbackCore(ctx, mockBot, update)
		require.Len(t, mockBot.AnsweredCallbacks, 1)
		require.Empty(t, mockBot.EditedMessages)
	})

	t.Run("edit amount action shows prompt", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("50.00"),
			Currency:    testCurrencySGD,
			Description: "Test Expense",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   callbackIDHandlers,
				From: models.User{ID: userID},
				Data: fmt.Sprintf(editAmountCallbackFmtCBT, expense.ID),
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   100,
						Chat: models.Chat{ID: 12345},
					},
				},
			},
		}
		b.handleEditCallbackCore(ctx, mockBot, update)
		require.Len(t, mockBot.AnsweredCallbacks, 1)
		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, editAmountTextCBT)
	})

	t.Run("edit category action shows selection", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("60.00"),
			Currency:    testCurrencySGD,
			Description: "Category Test",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   callbackIDHandlers,
				From: models.User{ID: userID},
				Data: fmt.Sprintf("edit_category_%d", expense.ID),
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   100,
						Chat: models.Chat{ID: 12345},
					},
				},
			},
		}
		b.handleEditCallbackCore(ctx, mockBot, update)
		require.Len(t, mockBot.AnsweredCallbacks, 1)
		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, selectCategoryTextCBT)
	})

	t.Run("edit description action shows prompt", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("65.00"),
			Currency:    testCurrencySGD,
			Description: "Description Test",
			Status:      appmodels.ExpenseStatusConfirmed,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   callbackIDHandlers,
				From: models.User{ID: userID},
				Data: fmt.Sprintf("edit_desc_%d", expense.ID),
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   100,
						Chat: models.Chat{ID: 12345},
					},
				},
			},
		}
		b.handleEditCallbackCore(ctx, mockBot, update)
		require.Len(t, mockBot.AnsweredCallbacks, 1)
		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Edit Description")
	})

	t.Run("edit_expense callback is delegated to inline action handler", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("80.00"),
			Currency:    testCurrencySGD,
			Description: "Inline Edit",
			Status:      appmodels.ExpenseStatusConfirmed,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   "callback-inline-edit",
				From: models.User{ID: userID},
				Data: fmt.Sprintf("edit_expense_%d", expense.ID),
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   101,
						Chat: models.Chat{ID: 12345},
					},
				},
			},
		}

		b.handleEditCallbackCore(ctx, mockBot, update)

		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Edit Expense #")
	})

	t.Run("user mismatch returns early", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		otherUserID := userID + 100

		err := b.userRepo.UpsertUser(ctx, &appmodels.User{
			ID:        otherUserID,
			Username:  "otheredituser",
			FirstName: otherFirstNameCBT,
		})
		require.NoError(t, err)

		expense := &appmodels.Expense{
			UserID:      otherUserID,
			Amount:      mustParseDecimal("70.00"),
			Currency:    testCurrencySGD,
			Description: "Other User",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err = b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   callbackIDHandlers,
				From: models.User{ID: userID},
				Data: fmt.Sprintf(editAmountCallbackFmtCBT, expense.ID),
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   100,
						Chat: models.Chat{ID: 12345},
					},
				},
			},
		}
		b.handleEditCallbackCore(ctx, mockBot, update)
		require.Len(t, mockBot.AnsweredCallbacks, 1)
		require.Empty(t, mockBot.EditedMessages)
	})
}

func TestPromptEditAmountCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500002)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "promptamountuser",
		FirstName: "Prompt",
	})
	require.NoError(t, err)

	t.Run(storesPendingEditPromptCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("25.50"),
			Currency:    testCurrencySGD,
			Description: "Test",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		b.promptEditAmountCore(ctx, mockBot, 12345, 100, expense)

		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, editAmountTextCBT)
		require.Contains(t, mockBot.EditedMessages[0].Text, "S$25.50 SGD")

		b.pendingEditsMu.RLock()
		pending, exists := b.pendingEdits[12345]
		b.pendingEditsMu.RUnlock()
		require.True(t, exists)
		require.Equal(t, expense.ID, pending.ExpenseID)
		require.Equal(t, amountTypeCBT, pending.EditType)
	})
}

func TestHandlePendingEditCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500003)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "pendinguser",
		FirstName: "Pending",
	})
	require.NoError(t, err)

	t.Run("nil message returns false", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := &models.Update{Message: nil}
		result := b.handlePendingEditCore(ctx, mockBot, update)
		require.False(t, result)
	})

	t.Run("empty text returns false", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := &models.Update{
			Message: &models.Message{
				Chat: models.Chat{ID: 12345},
				From: &models.User{ID: userID},
				Text: "",
			},
		}
		result := b.handlePendingEditCore(ctx, mockBot, update)
		require.False(t, result)
	})

	t.Run("no pending edit returns false", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := &models.Update{
			Message: &models.Message{
				Chat: models.Chat{ID: 99999},
				From: &models.User{ID: userID},
				Text: amount25CBT,
			},
		}
		result := b.handlePendingEditCore(ctx, mockBot, update)
		require.False(t, result)
	})

	t.Run("processes amount edit when pending", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal(amount10CBT),
			Currency:    testCurrencySGD,
			Description: "Original",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		chatID := int64(500003)
		b.pendingEditsMu.Lock()
		b.pendingEdits[chatID] = &pendingEdit{
			ExpenseID: expense.ID,
			EditType:  amountTypeCBT,
			MessageID: 100,
		}
		b.pendingEditsMu.Unlock()

		update := &models.Update{
			Message: &models.Message{
				Chat: models.Chat{ID: chatID},
				From: &models.User{ID: userID},
				Text: "35.00",
			},
		}

		result := b.handlePendingEditCore(ctx, mockBot, update)
		require.True(t, result)

		updated, err := b.expenseRepo.GetByID(ctx, expense.ID)
		require.NoError(t, err)
		require.Equal(t, "35", updated.Amount.StringFixed(0))
	})

	t.Run("processes description edit when pending", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal(amount10CBT),
			Currency:    testCurrencySGD,
			Description: "Old description",
			Merchant:    "Original merchant",
			Status:      appmodels.ExpenseStatusConfirmed,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		chatID := int64(500004)
		b.pendingEditsMu.Lock()
		b.pendingEdits[chatID] = &pendingEdit{
			ExpenseID: expense.ID,
			EditType:  descriptionTypeCBT,
			MessageID: 100,
		}
		b.pendingEditsMu.Unlock()

		update := &models.Update{
			Message: &models.Message{
				Chat: models.Chat{ID: chatID},
				From: &models.User{ID: userID},
				Text: "New description",
			},
		}

		result := b.handlePendingEditCore(ctx, mockBot, update)
		require.True(t, result)

		updated, err := b.expenseRepo.GetByID(ctx, expense.ID)
		require.NoError(t, err)
		require.Equal(t, "New description", updated.Description)
		require.Equal(t, "Original merchant", updated.Merchant)
	})
}

func TestPromptEditDescriptionCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500030)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "descriptionpromptuser",
		FirstName: "DescriptionPrompt",
	})
	require.NoError(t, err)

	t.Run(storesPendingEditPromptCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal(amount15CBT),
			Currency:    testCurrencySGD,
			Description: oldNameTextCBT,
			Merchant:    oldMerchantTextCBT,
			Status:      appmodels.ExpenseStatusConfirmed,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		chatID := int64(22223)
		b.promptEditDescriptionCore(ctx, mockBot, chatID, 100, expense)

		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Edit Description")
		require.Contains(t, mockBot.EditedMessages[0].Text, oldNameTextCBT)

		b.pendingEditsMu.RLock()
		pending, exists := b.pendingEdits[chatID]
		b.pendingEditsMu.RUnlock()
		require.True(t, exists)
		require.Equal(t, expense.ID, pending.ExpenseID)
		require.Equal(t, descriptionTypeCBT, pending.EditType)
	})
}

func TestProcessAmountEditCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500004)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "amountuser",
		FirstName: "Amount",
	})
	require.NoError(t, err)

	t.Run("invalid amount shows error", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		pending := &pendingEdit{ExpenseID: 1, EditType: amountTypeCBT, MessageID: 100}

		b.pendingEditsMu.Lock()
		b.pendingEdits[12345] = pending
		b.pendingEditsMu.Unlock()

		result := b.processAmountEditCore(ctx, mockBot, 12345, userID, pending, "invalid")
		require.True(t, result)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, "Invalid amount")
	})

	t.Run(expenseNotFoundShowsErrorCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		pending := &pendingEdit{ExpenseID: 99999, EditType: amountTypeCBT, MessageID: 100}

		result := b.processAmountEditCore(ctx, mockBot, 12345, userID, pending, amount25CBT)
		require.True(t, result)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, expenseNotFoundTextCBT)
	})

	t.Run(userMismatchReturnsSilentlyCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		otherUserID := userID + 100

		err := b.userRepo.UpsertUser(ctx, &appmodels.User{
			ID:        otherUserID,
			Username:  "otheramountuser",
			FirstName: otherFirstNameCBT,
		})
		require.NoError(t, err)

		expense := &appmodels.Expense{
			UserID:      otherUserID,
			Amount:      mustParseDecimal(amount15CBT),
			Currency:    testCurrencySGD,
			Description: otherFirstNameCBT,
			Status:      appmodels.ExpenseStatusDraft,
		}
		err = b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		pending := &pendingEdit{ExpenseID: expense.ID, EditType: amountTypeCBT, MessageID: 100}
		result := b.processAmountEditCore(ctx, mockBot, 12345, userID, pending, amount25CBT)
		require.True(t, result)
		require.Equal(t, 0, mockBot.SentMessageCount())
	})

	t.Run("valid amount updates expense", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal(amount20CBT),
			Currency:    testCurrencySGD,
			Description: "To Update",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		pending := &pendingEdit{ExpenseID: expense.ID, EditType: amountTypeCBT, MessageID: 100}
		result := b.processAmountEditCore(ctx, mockBot, 12345, userID, pending, "$45.50")
		require.True(t, result)

		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Amount Updated")
		require.Contains(t, mockBot.EditedMessages[0].Text, "S$45.50 SGD")

		updated, err := b.expenseRepo.GetByID(ctx, expense.ID)
		require.NoError(t, err)
		require.Equal(t, "45.50", updated.Amount.StringFixed(2))
	})
}

func TestHandleCancelEditCallbackCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500005)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "canceluser",
		FirstName: "Cancel",
	})
	require.NoError(t, err)

	t.Run(nilCallbackQueryReturnsEarlyCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := &models.Update{CallbackQuery: nil}
		b.handleCancelEditCallbackCore(ctx, mockBot, update)
		require.Empty(t, mockBot.AnsweredCallbacks)
	})

	t.Run("clears pending edit and returns to edit menu", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("30.00"),
			Currency:    testCurrencySGD,
			Description: "Cancel Test",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		chatID := int64(12345)
		b.pendingEditsMu.Lock()
		b.pendingEdits[chatID] = &pendingEdit{
			ExpenseID: expense.ID,
			EditType:  amountTypeCBT,
			MessageID: 100,
		}
		b.pendingEditsMu.Unlock()

		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   callbackIDHandlers,
				From: models.User{ID: userID},
				Data: fmt.Sprintf("cancel_edit_%d", expense.ID),
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   100,
						Chat: models.Chat{ID: chatID},
					},
				},
			},
		}
		b.handleCancelEditCallbackCore(ctx, mockBot, update)

		require.Len(t, mockBot.AnsweredCallbacks, 1)
		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Edit Expense")

		b.pendingEditsMu.RLock()
		_, exists := b.pendingEdits[chatID]
		b.pendingEditsMu.RUnlock()
		require.False(t, exists)
	})
}

func TestShowCategorySelectionCore(t *testing.T) {
	t.Parallel()
	categories := []appmodels.Category{{ID: 4, Name: "Food"}, {ID: 7, Name: "Rent"}, {ID: 9, Name: "Travel"}}
	for _, count := range []int{2, 3} {
		t.Run(fmt.Sprintf("%d categories", count), func(t *testing.T) {
			t.Parallel()
			b := &Bot{categoryCache: categories[:count]}
			b.categoryCacheExpiry = b.now().Add(CategoryCacheTTL)
			mockBot := mocks.NewMockBot()
			b.showCategorySelectionCore(t.Context(), mockBot, 12345, 100, &appmodels.Expense{ID: 42})

			require.Len(t, mockBot.EditedMessages, 1)
			msg := mockBot.EditedMessages[0]
			require.Contains(t, msg.Text, selectCategoryTextCBT)
			keyboard := requireInlineKeyboard(t, msg.ReplyMarkup)
			want := [][]string{{"set_category_42_4", "set_category_42_7"}}
			if count == 3 {
				want = append(want, []string{"set_category_42_9"})
			}
			want = append(want, []string{"create_category_42", "receipt_edit_42"})
			require.Len(t, keyboard.InlineKeyboard, len(want))
			for i, row := range want {
				require.Len(t, keyboard.InlineKeyboard[i], len(row))
				for j, data := range row {
					require.Equal(t, data, keyboard.InlineKeyboard[i][j].CallbackData)
				}
			}
		})
	}
}

func TestHandleSetCategoryCallbackCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500007)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "setcatuser",
		FirstName: "SetCat",
	})
	require.NoError(t, err)

	t.Run(nilCallbackQueryReturnsEarlyCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := &models.Update{CallbackQuery: nil}
		b.handleSetCategoryCallbackCore(ctx, mockBot, update)
		require.Empty(t, mockBot.AnsweredCallbacks)
	})

	t.Run("sets category and shows confirmation", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		categories, err := b.categoryRepo.GetAll(ctx)
		require.NoError(t, err)
		require.NotEmpty(t, categories)

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("55.00"),
			Currency:    testCurrencySGD,
			Description: "Set Category",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err = b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   callbackIDHandlers,
				From: models.User{ID: userID},
				Data: fmt.Sprintf("set_category_%d_%d", expense.ID, categories[0].ID),
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   100,
						Chat: models.Chat{ID: 12345},
					},
				},
			},
		}
		b.handleSetCategoryCallbackCore(ctx, mockBot, update)

		require.Len(t, mockBot.AnsweredCallbacks, 1)
		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Receipt Updated")
		require.Contains(t, mockBot.EditedMessages[0].Text, categories[0].Name)

		updated, err := b.expenseRepo.GetByID(ctx, expense.ID)
		require.NoError(t, err)
		require.NotNil(t, updated.CategoryID)
		require.Equal(t, categories[0].ID, *updated.CategoryID)
	})
}

func TestProcessCategoryCreateCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500008)
	b.cfg.WhitelistedUserIDs = []int64{userID}

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "createcatuser",
		FirstName: "CreateCat",
	})
	require.NoError(t, err)

	t.Run("empty name shows error", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		pending := &pendingEdit{ExpenseID: 1, EditType: categoryTypeCBT, MessageID: 100}

		result := b.processCategoryCreateCore(ctx, mockBot, 12345, userID, pending, "   ")
		require.True(t, result)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, cannotBeEmptyCBT)
	})

	t.Run("name too long shows error", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		pending := &pendingEdit{ExpenseID: 1, EditType: categoryTypeCBT, MessageID: 100}

		longName := "This category name is way too long and exceeds the fifty character limit"
		result := b.processCategoryCreateCore(ctx, mockBot, 12345, userID, pending, longName)
		require.True(t, result)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, "too long")
	})

	t.Run(expenseNotFoundShowsErrorCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		pending := &pendingEdit{ExpenseID: 99999, EditType: categoryTypeCBT, MessageID: 100}

		result := b.processCategoryCreateCore(ctx, mockBot, 12345, userID, pending, "NewCat")
		require.True(t, result)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, expenseNotFoundTextCBT)
	})

	t.Run("creates category and assigns to expense", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("65.00"),
			Currency:    testCurrencySGD,
			Description: "Create Cat Test",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		pending := &pendingEdit{ExpenseID: expense.ID, EditType: categoryTypeCBT, MessageID: 100}
		result := b.processCategoryCreateCore(ctx, mockBot, 12345, userID, pending, myNewCategoryCBT)
		require.True(t, result)

		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Category Created")
		require.Contains(t, mockBot.EditedMessages[0].Text, myNewCategoryCBT)

		updated, err := b.expenseRepo.GetByID(ctx, expense.ID)
		require.NoError(t, err)
		require.NotNil(t, updated.CategoryID)
	})

	t.Run("escapes HTML in created category name", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("66.00"),
			Currency:    testCurrencySGD,
			Description: "Create Cat Escape",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		pending := &pendingEdit{ExpenseID: expense.ID, EditType: categoryTypeCBT, MessageID: 100}
		result := b.processCategoryCreateCore(ctx, mockBot, 12345, userID, pending, "<b>Evil</b>")
		require.True(t, result)

		require.Len(t, mockBot.EditedMessages, 1)
		require.NotContains(t, mockBot.EditedMessages[0].Text, "<b>Evil</b>")
		require.Contains(t, mockBot.EditedMessages[0].Text, "&lt;b&gt;Evil&lt;/b&gt;")
	})
}

func TestProcessCategoryCreateCore_RequiresSuperadmin(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool) // WhitelistedUserIDs = [123456]

	userID := int64(500777)
	pending := &pendingEdit{ExpenseID: 1, EditType: categoryTypeCBT, MessageID: 100}

	mockBot := mocks.NewMockBot()
	result := b.processCategoryCreateCore(ctx, mockBot, 12345, userID, pending, "Sneaky")

	require.True(t, result)
	require.Equal(t, 1, mockBot.SentMessageCount())
	require.Contains(t, mockBot.LastSentMessage().Text, onlySuperadminsMsg)
}

func TestHandleCreateCategoryCallbackCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500009)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "createcallbackuser",
		FirstName: "CreateCallback",
	})
	require.NoError(t, err)

	t.Run(nilCallbackQueryReturnsEarlyCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		update := &models.Update{CallbackQuery: nil}
		b.handleCreateCategoryCallbackCore(ctx, mockBot, update)
		require.Empty(t, mockBot.AnsweredCallbacks)
	})

	t.Run("shows create category prompt", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("75.00"),
			Currency:    testCurrencySGD,
			Description: "Create Callback",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		update := &models.Update{
			CallbackQuery: &models.CallbackQuery{
				ID:   callbackIDHandlers,
				From: models.User{ID: userID},
				Data: fmt.Sprintf("create_category_%d", expense.ID),
				Message: models.MaybeInaccessibleMessage{
					Message: &models.Message{
						ID:   100,
						Chat: models.Chat{ID: 12345},
					},
				},
			},
		}
		b.handleCreateCategoryCallbackCore(ctx, mockBot, update)

		require.Len(t, mockBot.AnsweredCallbacks, 1)
		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, createNewCategoryTextCBT)
	})
}

func TestPromptEditMerchantCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500020)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "merchantpromptuser",
		FirstName: "MerchantPrompt",
	})
	require.NoError(t, err)

	t.Run(storesPendingEditPromptCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal(amount15CBT),
			Currency:    testCurrencySGD,
			Description: oldMerchantTextCBT,
			Merchant:    oldMerchantTextCBT,
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		chatID := int64(22222)
		b.promptEditMerchantCore(ctx, mockBot, chatID, 100, expense)

		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Edit Merchant")
		require.Contains(t, mockBot.EditedMessages[0].Text, oldMerchantTextCBT)

		b.pendingEditsMu.RLock()
		pending, exists := b.pendingEdits[chatID]
		b.pendingEditsMu.RUnlock()
		require.True(t, exists)
		require.Equal(t, expense.ID, pending.ExpenseID)
		require.Equal(t, merchantTypeCBT, pending.EditType)
	})

	t.Run("escapes HTML in merchant", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal(amount15CBT),
			Currency:    testCurrencySGD,
			Description: oldMerchantTextCBT,
			Merchant:    "<b>Evil</b>",
			Status:      appmodels.ExpenseStatusDraft,
		}
		require.NoError(t, b.expenseRepo.Create(ctx, expense))

		b.promptEditMerchantCore(ctx, mockBot, 22222, 100, expense)

		require.Len(t, mockBot.EditedMessages, 1)
		require.NotContains(t, mockBot.EditedMessages[0].Text, "<b>Evil</b>")
		require.Contains(t, mockBot.EditedMessages[0].Text, "&lt;b&gt;Evil&lt;/b&gt;")
	})
}

func TestProcessMerchantEditCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500021)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "merchantedituser",
		FirstName: "MerchantEdit",
	})
	require.NoError(t, err)

	t.Run("empty merchant shows error", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		chatID := int64(33333)
		pending := &pendingEdit{ExpenseID: 1, EditType: merchantTypeCBT, MessageID: 100}

		b.pendingEditsMu.Lock()
		b.pendingEdits[chatID] = pending
		b.pendingEditsMu.Unlock()

		result := b.processMerchantEditCore(ctx, mockBot, chatID, userID, pending, "   ")
		require.True(t, result)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, cannotBeEmptyCBT)
	})

	t.Run(expenseNotFoundShowsErrorCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		pending := &pendingEdit{ExpenseID: 99999, EditType: merchantTypeCBT, MessageID: 100}

		result := b.processMerchantEditCore(ctx, mockBot, 33334, userID, pending, newMerchantCBT)
		require.True(t, result)
		require.Equal(t, 1, mockBot.SentMessageCount())
		require.Contains(t, mockBot.LastSentMessage().Text, expenseNotFoundTextCBT)
	})

	t.Run(userMismatchReturnsSilentlyCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		otherUserID := userID + 100

		err := b.userRepo.UpsertUser(ctx, &appmodels.User{
			ID:        otherUserID,
			Username:  "othermerchantuser",
			FirstName: otherFirstNameCBT,
		})
		require.NoError(t, err)

		expense := &appmodels.Expense{
			UserID:      otherUserID,
			Amount:      mustParseDecimal(amount10CBT),
			Currency:    testCurrencySGD,
			Description: "Other Merchant",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err = b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		pending := &pendingEdit{ExpenseID: expense.ID, EditType: merchantTypeCBT, MessageID: 100}
		result := b.processMerchantEditCore(ctx, mockBot, 33335, userID, pending, newMerchantCBT)
		require.True(t, result)
		require.Equal(t, 0, mockBot.SentMessageCount())
	})

	t.Run("valid merchant updates expense", func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		// Seed a cross-currency-style row where Description diverges from Merchant
		// (it carries the FX original-amount note). Editing the merchant must only
		// touch Merchant and leave Description/FX note intact.
		const fxNote = "Old Name [orig: 15.00 USD -> 20.00 SGD @ 1.3333 (2026-01-01)]"
		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal(amount20CBT),
			Currency:    testCurrencySGD,
			Description: fxNote,
			Merchant:    oldNameTextCBT,
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		pending := &pendingEdit{ExpenseID: expense.ID, EditType: merchantTypeCBT, MessageID: 100}
		result := b.processMerchantEditCore(ctx, mockBot, 33336, userID, pending, newRestaurantTextCBT)
		require.True(t, result)

		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, "Merchant Updated")
		require.Contains(t, mockBot.EditedMessages[0].Text, newRestaurantTextCBT)

		updated, err := b.expenseRepo.GetByID(ctx, expense.ID)
		require.NoError(t, err)
		require.Equal(t, newRestaurantTextCBT, updated.Merchant)
		require.Equal(t, fxNote, updated.Description,
			"editing merchant must not overwrite the divergent Description / FX note")
	})

	t.Run("clears pending edit on success", func(t *testing.T) {
		mockBot := mocks.NewMockBot()
		chatID := int64(33337)

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal(amount15CBT),
			Currency:    testCurrencySGD,
			Description: clearTestTextCBT,
			Merchant:    clearTestTextCBT,
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		pending := &pendingEdit{ExpenseID: expense.ID, EditType: merchantTypeCBT, MessageID: 100}
		b.pendingEditsMu.Lock()
		b.pendingEdits[chatID] = pending
		b.pendingEditsMu.Unlock()

		result := b.processMerchantEditCore(ctx, mockBot, chatID, userID, pending, "Updated Merchant")
		require.True(t, result)

		b.pendingEditsMu.RLock()
		_, exists := b.pendingEdits[chatID]
		b.pendingEditsMu.RUnlock()
		require.False(t, exists)
	})
}

func TestPromptCreateCategoryCore(t *testing.T) {
	ctx := context.Background()
	pool := testDB(ctx, t)
	b := setupTestBot(t, pool)
	userID := int64(500010)

	err := b.userRepo.UpsertUser(ctx, &appmodels.User{
		ID:        userID,
		Username:  "promptcatuser",
		FirstName: "PromptCat",
	})
	require.NoError(t, err)

	t.Run(storesPendingEditPromptCBT, func(t *testing.T) {
		mockBot := mocks.NewMockBot()

		expense := &appmodels.Expense{
			UserID:      userID,
			Amount:      mustParseDecimal("85.00"),
			Currency:    testCurrencySGD,
			Description: "Prompt Cat",
			Status:      appmodels.ExpenseStatusDraft,
		}
		err := b.expenseRepo.Create(ctx, expense)
		require.NoError(t, err)

		chatID := int64(12345)
		b.promptCreateCategoryCore(ctx, mockBot, chatID, 100, expense)

		require.Len(t, mockBot.EditedMessages, 1)
		require.Contains(t, mockBot.EditedMessages[0].Text, createNewCategoryTextCBT)

		b.pendingEditsMu.RLock()
		pending, exists := b.pendingEdits[chatID]
		b.pendingEditsMu.RUnlock()
		require.True(t, exists)
		require.Equal(t, expense.ID, pending.ExpenseID)
		require.Equal(t, categoryTypeCBT, pending.EditType)
	})
}

func TestCallbackHandlers_InaccessibleMessageNoPanic(t *testing.T) {
	t.Parallel()

	handlers := []struct {
		name string
		run  func(context.Context, TelegramAPI, *models.Update)
	}{
		{"edit", (&Bot{}).handleEditCallbackCore},
		{"cancel_edit", (&Bot{}).handleCancelEditCallbackCore},
		{"set_category", (&Bot{}).handleSetCategoryCallbackCore},
		{"create_category", (&Bot{}).handleCreateCategoryCallbackCore},
		{"expense_action", (&Bot{}).handleExpenseActionCallbackCore},
		{"confirm_delete", (&Bot{}).handleConfirmDeleteCallbackCore},
		{"back_to_expense", (&Bot{}).handleBackToExpenseCallbackCore},
		{"receipt", (&Bot{}).handleReceiptCallbackCore},
	}

	for _, h := range handlers {
		t.Run(h.name, func(t *testing.T) {
			t.Parallel()

			update := &models.Update{
				CallbackQuery: &models.CallbackQuery{
					ID:   "cb",
					From: models.User{ID: 1},
					Data: "ignored",
					Message: models.MaybeInaccessibleMessage{
						Type:    models.MaybeInaccessibleMessageTypeInaccessibleMessage,
						Message: nil,
					},
				},
			}

			mockBot := mocks.NewMockBot()
			require.NotPanics(t, func() {
				h.run(context.Background(), mockBot, update)
			})
		})
	}
}
