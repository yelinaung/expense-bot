package bot

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	appmodels "gitlab.com/yelinaung/expense-bot/internal/models"
)

func TestAnalyzeExpenseHabit(t *testing.T) {
	t.Parallel()

	loc := time.FixedZone("SGT", 8*60*60)
	food := &appmodels.Category{Name: "Food"}
	travel := &appmodels.Category{Name: "Travel"}
	selfCare := "Self-care"
	necessity := "Necessity"
	worth := true
	notWorth := false
	reviewedAt := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)

	reviewed := []appmodels.Expense{
		{
			Amount:      decimal.RequireFromString("10.00"),
			Currency:    "SGD",
			Category:    food,
			WorthIt:     &worth,
			SpendDriver: &selfCare,
			ReviewedAt:  &reviewedAt,
			CreatedAt:   time.Date(2026, 6, 9, 10, 0, 0, 0, loc),
		},
		{
			Amount:      decimal.RequireFromString("12.00"),
			Currency:    "USD",
			Category:    food,
			WorthIt:     &worth,
			SpendDriver: &selfCare,
			ReviewedAt:  &reviewedAt,
			CreatedAt:   time.Date(2026, 6, 10, 10, 0, 0, 0, loc),
		},
		{
			Amount:      decimal.RequireFromString("30.00"),
			Currency:    "SGD",
			Category:    travel,
			WorthIt:     &notWorth,
			SpendDriver: &necessity,
			ReviewedAt:  &reviewedAt,
			CreatedAt:   time.Date(2026, 6, 11, 10, 0, 0, 0, loc),
		},
		{
			Amount:      decimal.RequireFromString("40.00"),
			Currency:    "SGD",
			Category:    travel,
			WorthIt:     &notWorth,
			SpendDriver: &necessity,
			ReviewedAt:  &reviewedAt,
			CreatedAt:   time.Date(2026, 6, 11, 16, 0, 0, 0, loc),
		},
		{
			Amount:     decimal.RequireFromString("5.00"),
			Currency:   "SGD",
			WorthIt:    &notWorth,
			ReviewedAt: &reviewedAt,
			CreatedAt:  time.Date(2026, 6, 12, 10, 0, 0, 0, loc),
		},
	}

	tests := []struct {
		name                         string
		totalCount                   int
		reviewed                     []appmodels.Expense
		loc                          *time.Location
		periodLabel                  string
		wantReviewedCount            int
		wantWorthItCount             int
		wantNotWorthItCount          int
		wantWorthItByCurrency        map[string]string
		wantNotWorthItByCurrency     map[string]string
		wantBestValueCategory        string
		wantMostRegrettedCategory    string
		wantTopDriver                spendingDriver
		wantBusiestNotWorthItWeekday time.Weekday
		wantHasBusiestWeekday        bool
	}{
		{
			name:                         "multi-currency and category rules",
			totalCount:                   6,
			reviewed:                     reviewed,
			loc:                          loc,
			periodLabel:                  "June 2026",
			wantReviewedCount:            5,
			wantWorthItCount:             2,
			wantNotWorthItCount:          3,
			wantWorthItByCurrency:        map[string]string{"SGD": "10.00", "USD": "12.00"},
			wantNotWorthItByCurrency:     map[string]string{"SGD": "75.00"},
			wantBestValueCategory:        "Food",
			wantMostRegrettedCategory:    "Travel",
			wantTopDriver:                spendingDriver("Necessity"),
			wantBusiestNotWorthItWeekday: time.Thursday,
			wantHasBusiestWeekday:        true,
		},
		{
			name:                     "no reviewed expenses",
			totalCount:               1,
			loc:                      time.UTC,
			periodLabel:              "This week",
			wantWorthItByCurrency:    map[string]string{},
			wantNotWorthItByCurrency: map[string]string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			summary := analyzeExpenseHabit(tt.totalCount, tt.reviewed, tt.loc, tt.periodLabel)

			require.Equal(t, tt.periodLabel, summary.PeriodLabel)
			require.Equal(t, tt.totalCount, summary.TotalCount)
			require.Equal(t, tt.wantReviewedCount, summary.ReviewedCount)
			require.Equal(t, tt.wantWorthItCount, summary.WorthItCount)
			require.Equal(t, tt.wantNotWorthItCount, summary.NotWorthItCount)
			requireCurrencyTotals(t, tt.wantWorthItByCurrency, summary.WorthItByCurrency)
			requireCurrencyTotals(t, tt.wantNotWorthItByCurrency, summary.NotWorthItByCurrency)
			require.Equal(t, tt.wantBestValueCategory, summary.BestValueCategory)
			require.Equal(t, tt.wantMostRegrettedCategory, summary.MostRegrettedCategory)
			require.Equal(t, tt.wantTopDriver, summary.TopDriver)
			require.Equal(t, tt.wantHasBusiestWeekday, summary.HasBusiestNotWorthItWeekday)
			if tt.wantHasBusiestWeekday {
				require.Equal(t, tt.wantBusiestNotWorthItWeekday, summary.BusiestNotWorthItWeekday)
			}
		})
	}
}

func TestAnalyzeExpenseHabitRanksByShare(t *testing.T) {
	t.Parallel()
	food := &appmodels.Category{Name: "Food"}
	travel := &appmodels.Category{Name: "Travel"}
	yes, no := true, false
	monday := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	reviews := []appmodels.Expense{
		{Category: food, WorthIt: &yes},
		{Category: food, WorthIt: &yes},
		{Category: travel, WorthIt: &yes},
		{Category: travel, WorthIt: &yes},
		{Category: travel, WorthIt: &yes},
		{Category: travel, WorthIt: &no, CreatedAt: monday},
		{Category: travel, WorthIt: &no, CreatedAt: monday.AddDate(0, 0, 1)},
	}

	summary := analyzeExpenseHabit(len(reviews), reviews, time.UTC, "This week")
	require.Equal(t, "Food", summary.BestValueCategory, "2 of 2 beats 3 of 5")
	require.Equal(t, "Travel", summary.MostRegrettedCategory)
	require.Equal(t, time.Monday, summary.BusiestNotWorthItWeekday)
}

func TestAnalyzeExpenseHabitCategoryTiebreakers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name               string
		reviewedByCategory map[string]int
		wantCategory       string
	}{
		{
			name:               "equal rates prefer more matching reviews over alphabetical order",
			reviewedByCategory: map[string]int{"Food": 2, "Travel": 4},
			wantCategory:       "Travel",
		},
		{
			name:               "equal rates and counts prefer alphabetical order",
			reviewedByCategory: map[string]int{"Food": 2, "Travel": 2},
			wantCategory:       "Food",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var reviewed []appmodels.Expense
			for category, count := range tt.reviewedByCategory {
				for i := range count {
					worth := i%2 == 0
					reviewed = append(reviewed, appmodels.Expense{
						Category: &appmodels.Category{Name: category},
						WorthIt:  &worth,
					})
				}
			}

			summary := analyzeExpenseHabit(len(reviewed), reviewed, time.UTC, "This week")

			require.Equal(t, tt.wantCategory, summary.BestValueCategory)
			require.Equal(t, tt.wantCategory, summary.MostRegrettedCategory)
		})
	}
}

func requireCurrencyTotals(t *testing.T, want map[string]string, got map[string]decimal.Decimal) {
	t.Helper()

	require.Len(t, got, len(want))
	for currency, amount := range want {
		require.True(t, decimal.RequireFromString(amount).Equal(got[currency]))
	}
}

func TestReviewCallbackDataAndKeyboards(t *testing.T) {
	t.Parallel()

	driverKeyboard := buildDriverKeyboard(123, true, true)
	require.NotEmpty(t, driverKeyboard.InlineKeyboard)
	first := driverKeyboard.InlineKeyboard[0][0]
	require.Equal(t, "Necessity", first.Text)
	require.LessOrEqual(t, len(first.CallbackData), 64)

	callback := parseDriverCallback(first.CallbackData)
	require.True(t, callback.ok)
	require.Equal(t, 123, callback.expenseID)
	require.True(t, callback.worthIt)
	require.Zero(t, callback.driverIndex)
	require.True(t, callback.advance)

	// Confirmation-flow driver keyboard encodes advance=false so completing the
	// reflection returns to the confirmation instead of advancing the backlog.
	confirmDriverKeyboard := buildDriverKeyboard(123, true, false)
	confirmCallback := parseDriverCallback(confirmDriverKeyboard.InlineKeyboard[0][0].CallbackData)
	require.True(t, confirmCallback.ok)
	require.False(t, confirmCallback.advance)

	reflectionKeyboard := buildExpenseReflectionKeyboard(456)
	require.Len(t, reflectionKeyboard.InlineKeyboard, 2)
	require.Len(t, reflectionKeyboard.InlineKeyboard[1], 3)
	require.Equal(t, "review_cw_456", reflectionKeyboard.InlineKeyboard[1][0].CallbackData)
	require.Equal(t, "review_cnw_456", reflectionKeyboard.InlineKeyboard[1][1].CallbackData)
	require.Equal(t, "review_later_456", reflectionKeyboard.InlineKeyboard[1][2].CallbackData)
}

func TestFormatHabitSummary_PerCurrencyTotals(t *testing.T) {
	t.Parallel()

	summary := habitSummary{
		PeriodLabel:           "Last 90 days",
		TotalCount:            3,
		ReviewedCount:         2,
		WorthItCount:          1,
		NotWorthItCount:       1,
		WorthItByCurrency:     map[string]decimal.Decimal{"SGD": decimal.RequireFromString("12.50")},
		NotWorthItByCurrency:  map[string]decimal.Decimal{"USD": decimal.RequireFromString("8.25")},
		TopDriver:             "Convenience",
		BestValueCategory:     "Food",
		MostRegrettedCategory: "Travel",
	}

	text := formatHabitSummary(&summary)

	require.Contains(t, text, "SGD: S$12.50")
	require.Contains(t, text, "USD: $8.25")
	require.Contains(t, text, "Top driver: Convenience")
	require.Contains(t, text, "Best-value category: Food")
	require.Contains(t, text, "Most-regretted category: Travel")
	require.Contains(t, text, "not-worth-it spending showed up most often in Travel")
}

func TestFormatHabitSummaryWithoutCategoryHistory(t *testing.T) {
	t.Parallel()
	summary := habitSummary{TotalCount: 1, ReviewedCount: 1, TopDriver: "Convenience"}
	require.Contains(t, formatHabitSummary(&summary), "Your most common spending driver was Convenience.")
}
