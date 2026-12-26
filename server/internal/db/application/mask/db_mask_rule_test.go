package mask

import (
	"context"
	"testing"

	"mayfly-go/internal/db/domain/entity"
	"mayfly-go/internal/db/domain/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeMaskRuleRepo struct {
	repository.MaskRule
	saved   *entity.DbMaskRule
	deleted []uint64
	byID    *entity.DbMaskRule
}

func (f *fakeMaskRuleRepo) SaveAllColumns(_ context.Context, rule *entity.DbMaskRule) error {
	f.saved = rule
	return nil
}

func (f *fakeMaskRuleRepo) GetById(ctx context.Context, id uint64, _ ...string) (*entity.DbMaskRule, error) {
	if f.byID == nil || f.byID.Id != id {
		return nil, assert.AnError
	}
	return f.byID, nil
}

func (f *fakeMaskRuleRepo) DeleteById(_ context.Context, id ...uint64) error {
	f.deleted = append(f.deleted, id...)
	return nil
}

type fakeMaskColumnRepo struct {
	repository.MaskColumn
	saved   *entity.DbMaskColumn
	deleted []uint64
}

func (f *fakeMaskColumnRepo) SaveAllColumns(_ context.Context, tag *entity.DbMaskColumn) error {
	f.saved = tag
	return nil
}

func (f *fakeMaskColumnRepo) DeleteById(_ context.Context, id ...uint64) error {
	f.deleted = append(f.deleted, id...)
	return nil
}

func TestSaveRuleRejectsInvalidConfiguration(t *testing.T) {
	cases := []struct {
		name string
		rule *entity.DbMaskRule
	}{
		{"invalid match type", &entity.DbMaskRule{MatchType: 99, Algorithm: "full"}},
		{"invalid algorithm", &entity.DbMaskRule{MatchType: entity.MaskMatchTypeExact, Algorithm: "not-exist"}},
		{"invalid regex", &entity.DbMaskRule{MatchType: entity.MaskMatchTypeRegex, Pattern: "(", Algorithm: "full"}},
		{"invalid params", &entity.DbMaskRule{MatchType: entity.MaskMatchTypeExact, Pattern: "phone", Algorithm: "full", Params: "not-json"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeMaskRuleRepo{}
			app := &MaskAppImpl{maskRuleRepo: repo}
			require.Error(t, app.SaveRule(context.Background(), tc.rule))
			assert.Nil(t, repo.saved)
			assert.Zero(t, app.planCache.version)
		})
	}
}

func TestSaveRulePersistsDisabledRuleAndInvalidatesPlanCache(t *testing.T) {
	repo := &fakeMaskRuleRepo{}
	app := &MaskAppImpl{maskRuleRepo: repo}
	rule := &entity.DbMaskRule{
		Name: "disabled", MatchType: entity.MaskMatchTypeExact, Pattern: "phone",
		Algorithm: "full", Status: entity.MaskRuleStatusDisabled, Weight: 10,
	}

	require.NoError(t, app.SaveRule(context.Background(), rule))
	assert.Same(t, rule, repo.saved)
	assert.Equal(t, int64(1), app.planCache.version)

	require.NoError(t, app.DeleteRule(context.Background(), rule.Id))
	assert.Equal(t, []uint64{rule.Id}, repo.deleted)
	assert.Equal(t, int64(2), app.planCache.version)
}

func TestGetTagPageListWithoutInstanceRequiresAccessibleScope(t *testing.T) {
	repo := &fakeMaskColumnRepo{}
	app := &MaskAppImpl{maskColumnRepo: repo}
	page, err := app.GetTagPageList(context.Background(), &entity.DbMaskColumnQuery{})
	require.NoError(t, err)
	assert.Zero(t, page.Total)
	assert.Empty(t, page.List)
}

func TestSaveTagValidationAndActions(t *testing.T) {
	t.Run("missing instance", func(t *testing.T) {
		repo := &fakeMaskColumnRepo{}
		app := &MaskAppImpl{maskColumnRepo: repo}
		require.Error(t, app.SaveTag(context.Background(), &entity.DbMaskColumn{Action: entity.MaskColumnActionExempt}))
		assert.Nil(t, repo.saved)
	})

	t.Run("bind requires algorithm or rule", func(t *testing.T) {
		repo := &fakeMaskColumnRepo{}
		app := &MaskAppImpl{maskColumnRepo: repo}
		require.Error(t, app.SaveTag(context.Background(), &entity.DbMaskColumn{InstanceCode: "inst_7", Action: entity.MaskColumnActionBind}))
		assert.Nil(t, repo.saved)
	})

	t.Run("bind rejects unknown algorithm", func(t *testing.T) {
		repo := &fakeMaskColumnRepo{}
		app := &MaskAppImpl{maskColumnRepo: repo}
		require.Error(t, app.SaveTag(context.Background(), &entity.DbMaskColumn{InstanceCode: "inst_7", Action: entity.MaskColumnActionBind, Algorithm: "not-exist"}))
		assert.Nil(t, repo.saved)
	})

	t.Run("bind resolves existing rule", func(t *testing.T) {
		ruleRepo := &fakeMaskRuleRepo{byID: &entity.DbMaskRule{Id: 3}}
		columnRepo := &fakeMaskColumnRepo{}
		app := &MaskAppImpl{maskRuleRepo: ruleRepo, maskColumnRepo: columnRepo}
		tag := &entity.DbMaskColumn{InstanceCode: "inst_7", Action: entity.MaskColumnActionBind, RuleId: 3}
		require.NoError(t, app.SaveTag(context.Background(), tag))
		assert.Same(t, tag, columnRepo.saved)
	})

	t.Run("exempt needs no binding", func(t *testing.T) {
		repo := &fakeMaskColumnRepo{}
		app := &MaskAppImpl{maskColumnRepo: repo}
		tag := &entity.DbMaskColumn{InstanceCode: "inst_7", Action: entity.MaskColumnActionExempt}
		require.NoError(t, app.SaveTag(context.Background(), tag))
		assert.Same(t, tag, repo.saved)
		assert.Equal(t, int64(1), app.planCache.version)
	})

	t.Run("invalid action and params", func(t *testing.T) {
		for _, tag := range []*entity.DbMaskColumn{
			{InstanceCode: "inst_7", Action: 99},
			{InstanceCode: "inst_7", Action: entity.MaskColumnActionExempt, Params: "not-json"},
		} {
			repo := &fakeMaskColumnRepo{}
			app := &MaskAppImpl{maskColumnRepo: repo}
			require.Error(t, app.SaveTag(context.Background(), tag))
			assert.Nil(t, repo.saved)
		}
	})
}
