package metadb

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	agentopsentity "mayfly-go/internal/agentops/domain/entity"
	agentopsrepo "mayfly-go/internal/agentops/domain/repository"
	aientity "mayfly-go/internal/ai/domain/entity"
	airepo "mayfly-go/internal/ai/domain/repository"
	sysentity "mayfly-go/internal/sys/domain/entity"
	tagentity "mayfly-go/internal/tag/domain/entity"
	tagrepo "mayfly-go/internal/tag/domain/repository"
	"mayfly-go/pkg/ioc"
	"mayfly-go/pkg/model"

	"github.com/stretchr/testify/require"
)

// TestPostgresAdditionalModulesBusiness 覆盖 tag / ai / agentops 模块在真实 PostgreSQL 元数据库上的业务链路。
func TestPostgresAdditionalModulesBusiness(t *testing.T) {
	db := setupPostgresBusinessDB(t)
	ctx := context.Background()

	t.Run("tag", func(t *testing.T) {
		tagTreeRepo := ioc.Get[tagrepo.TagTree]()
		tagRelateRepo := ioc.Get[tagrepo.TagTreeRelate]()
		teamRepo := ioc.Get[tagrepo.Team]()
		teamMemberRepo := ioc.Get[tagrepo.TeamMember]()

		// 使用带名称的独立账号验证成员联表投影（a.name）与 t.account_id 过滤
		account := &sysentity.Account{
			Name: "Tag Member Name", Username: "tag_member_pg", Password: "x", Status: sysentity.AccountEnable,
		}
		account.FillBaseInfo(nil)
		require.NoError(t, db.Create(account).Error)

		tag := &tagentity.TagTree{
			Type: tagentity.TagTypeTag, Code: "PgTeamTag", CodePath: "/PGTeamTag/", Name: "Pg Tag Root", Remark: "r",
		}
		tag.FillBaseInfo(nil)
		require.NoError(t, tagTreeRepo.Insert(ctx, tag))
		require.NotZero(t, tag.Id)

		// 名称模糊搜索跨方言不区分大小写
		var trees []*tagentity.TagTree
		require.NoError(t, tagTreeRepo.SelectByCondition(ctx, &tagentity.TagTreeQuery{Name: "PG TAG ROOT"}, &trees))
		require.Len(t, trees, 1)
		require.Equal(t, tag.Id, trees[0].Id)

		// code_path 前缀匹配（手写 LOWER LIKE，多前缀 OR 拼接，按字面转义）
		trees = nil
		require.NoError(t, tagTreeRepo.SelectByCondition(ctx, &tagentity.TagTreeQuery{
			CodePathPrefixes: []string{"/pgteamt", "/absent/"},
		}, &trees))
		require.Len(t, trees, 1)
		require.Equal(t, "/PGTeamTag/", trees[0].CodePath)

		now := time.Now()
		team := &tagentity.Team{
			Name:              "Pg Ops Team",
			ValidityStartDate: ptrTime(now.Add(-time.Hour)),
			ValidityEndDate:   ptrTime(now.Add(24 * time.Hour)),
			Remark:            "team remark",
		}
		team.FillBaseInfo(nil)
		require.NoError(t, teamRepo.Insert(ctx, team))

		teamPage, err := teamRepo.GetPageList(ctx, &tagentity.TeamQuery{
			PageParam: model.PageParam{PageNum: 1, PageSize: 10},
			Name:      "pg ops",
		})
		require.NoError(t, err)
		require.EqualValues(t, 1, teamPage.Total)
		require.Equal(t, team.Id, teamPage.List[0].Id)

		member := &tagentity.TeamMember{TeamId: team.Id, AccountId: account.Id, Username: "tag_member_pg"}
		member.FillBaseInfo(nil)
		require.NoError(t, teamMemberRepo.Insert(ctx, member))

		exist, err := teamMemberRepo.IsExist(ctx, team.Id, account.Id)
		require.NoError(t, err)
		require.True(t, exist)

		// 联表分页：按 accountId 过滤 + a.username 大小写不敏感模糊 + a.name / t.* 投影扫描
		memberPage, err := teamMemberRepo.GetPageList(ctx, &tagentity.TeamMember{
			TeamId: team.Id, AccountId: account.Id, Username: "TAG_MEMBER",
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, memberPage.Total)
		require.Equal(t, team.Id, memberPage.List[0].TeamId)
		require.Equal(t, account.Id, memberPage.List[0].AccountId)
		require.Equal(t, "tag_member_pg", memberPage.List[0].Username)
		require.Equal(t, "Tag Member Name", memberPage.List[0].Name)

		relate := &tagentity.TagTreeRelate{
			TagId: tag.Id, RelateId: team.Id, RelateType: tagentity.TagRelateTypeTeam,
		}
		relate.FillBaseInfo(nil)
		require.NoError(t, tagRelateRepo.Insert(ctx, relate))

		relateIds, err := tagRelateRepo.SelectRelateIdsByTagPaths(ctx, tagentity.TagRelateTypeTeam, "/PGTeamTag/")
		require.NoError(t, err)
		require.Equal(t, []uint64{team.Id}, relateIds)

		// 团队账号反查（资源标签迁移/删除后失效账号缓存用）：空入参不查库，命中团队关联返回成员账号
		accountIds, err := tagRelateRepo.SelectTeamAccountIdsByTagIds(ctx, []uint64{tag.Id})
		require.NoError(t, err)
		require.Equal(t, []uint64{account.Id}, accountIds)
		emptyAccountIds, err := tagRelateRepo.SelectTeamAccountIdsByTagIds(ctx, nil)
		require.NoError(t, err)
		require.Empty(t, emptyAccountIds)

		tagPaths, err := tagRelateRepo.SelectTagPathsByRelate(ctx, tagentity.TagRelateTypeTeam, team.Id)
		require.NoError(t, err)
		require.Equal(t, []string{"/PGTeamTag/"}, tagPaths)

		validTeamIds, err := teamRepo.SelectTeamIdsByAccountId(ctx, account.Id)
		require.NoError(t, err)
		require.Equal(t, []uint64{team.Id}, validTeamIds)

		accountTagPaths, err := tagRelateRepo.SelectTagPathsByAccountId(ctx, account.Id)
		require.NoError(t, err)
		require.Equal(t, []string{"/PGTeamTag/"}, accountTagPaths)
	})

	t.Run("ai", func(t *testing.T) {
		memoryRepo := ioc.Get[airepo.Memory]()
		conversationRepo := ioc.Get[airepo.Conversation]()
		turnItemRepo := ioc.Get[airepo.TurnItem]()
		skillRepo := ioc.Get[airepo.Skill]()
		skillResRepo := ioc.Get[airepo.SkillResource]()
		pluginRepo := ioc.Get[airepo.PluginInstance]()

		mem := &aientity.Memory{
			UserId: "u-pg", Type: "fact", Content: "Prefers Postgres Production", Tags: `["editor","pg"]`,
		}
		mem.FillBaseInfo(nil)
		require.NoError(t, memoryRepo.Insert(ctx, mem))

		percentMem := &aientity.Memory{
			UserId: "u-pg", Type: "fact", Content: "100 percent literal", Tags: `["100%"]`,
		}
		percentMem.FillBaseInfo(nil)
		require.NoError(t, memoryRepo.Insert(ctx, percentMem))

		// 关键词与标签过滤均为大小写不敏感
		found, err := memoryRepo.SelectByUser(ctx, "u-pg", []string{"postgres"}, []string{"PG"}, 10)
		require.NoError(t, err)
		require.Len(t, found, 1)
		require.Equal(t, mem.Id, found[0].Id)

		// LIKE 通配符必须被转义：搜 % 只应匹配字面百分号（content 无 %、tags 含 "100%"），而非匹配全部 2 条
		wildcard, err := memoryRepo.SelectByUser(ctx, "u-pg", []string{"%"}, nil, 10)
		require.NoError(t, err)
		require.Len(t, wildcard, 1)
		require.Equal(t, percentMem.Id, wildcard[0].Id)

		all, err := memoryRepo.SelectByUser(ctx, "u-pg", nil, nil, 10)
		require.NoError(t, err)
		require.Len(t, all, 2)

		conv := &aientity.Conversation{
			Code: "conv-pg-1", Title: "PG Chat", Status: aientity.ConversationStatusActive, Source: aientity.ConversationSourceUser,
		}
		conv.FillBaseInfo(nil)
		require.NoError(t, conversationRepo.Insert(ctx, conv))
		require.NotZero(t, conv.Id)

		newItem := func(turnId, itemId, itemType string) *aientity.TurnItem {
			item := &aientity.TurnItem{
				ConversationId: conv.Id, TurnId: turnId, ItemId: itemId, ItemType: itemType,
				Payload: `{"text":"hello"}`, Status: aientity.ItemStatusSuccess,
			}
			item.FillBaseInfo(nil)
			return item
		}
		require.NoError(t, turnItemRepo.Insert(ctx, newItem("turn-0001", "a1", aientity.ItemTypeMessage)))
		require.NoError(t, turnItemRepo.Insert(ctx, newItem("turn-0001", "a2", aientity.ItemTypeReasoning)))
		require.NoError(t, turnItemRepo.Insert(ctx, newItem("turn-0001", "a3", aientity.ItemTypeToolCall)))
		require.NoError(t, turnItemRepo.Insert(ctx, newItem("turn-0002", "b1", aientity.ItemTypeMessage)))

		items, err := turnItemRepo.SelectByTurnId(ctx, conv.Id, "turn-0001")
		require.NoError(t, err)
		require.Len(t, items, 3)
		require.Equal(t, "a1", items[0].ItemId)
		require.Equal(t, "a3", items[2].ItemId)

		// 最近消息排除 reasoning/turn_notice/context_compaction 并保持时间正序
		recent, err := turnItemRepo.SelectRecentByConvId(ctx, conv.Id, 10)
		require.NoError(t, err)
		require.Len(t, recent, 3)
		for _, it := range recent {
			require.NotEqual(t, aientity.ItemTypeReasoning, it.ItemType)
		}
		require.Equal(t, "a1", recent[0].ItemId)
		require.Equal(t, "b1", recent[2].ItemId)

		groups, err := turnItemRepo.SelectTurnGroups(ctx, conv.Id, "", 10)
		require.NoError(t, err)
		require.Len(t, groups, 2)
		require.Equal(t, "turn-0002", groups[0].TurnId)
		require.Equal(t, "turn-0001", groups[1].TurnId)
		require.Len(t, groups[1].Items, 3)

		olderGroups, err := turnItemRepo.SelectTurnGroups(ctx, conv.Id, "turn-0002", 10)
		require.NoError(t, err)
		require.Len(t, olderGroups, 1)
		require.Equal(t, "turn-0001", olderGroups[0].TurnId)

		// 批量插入（AI 会话批量落 TurnItem 的实际路径）
		batchItems := []*aientity.TurnItem{
			{ConversationId: conv.Id, TurnId: "turn-batch", ItemId: "c1", ItemType: aientity.ItemTypeMessage, Payload: `{"i":1}`, Status: aientity.ItemStatusSuccess},
			{ConversationId: conv.Id, TurnId: "turn-batch", ItemId: "c2", ItemType: aientity.ItemTypeMessage, Payload: `{"i":2}`, Status: aientity.ItemStatusSuccess},
		}
		require.NoError(t, turnItemRepo.BatchInsert(ctx, batchItems))
		require.NotZero(t, batchItems[0].Id)
		require.NotZero(t, batchItems[1].Id)
		batchFetched, err := turnItemRepo.SelectByTurnId(ctx, conv.Id, "turn-batch")
		require.NoError(t, err)
		require.Len(t, batchFetched, 2)

		skill := &aientity.Skill{
			Code: "pg-skill", Name: "PG Skill", Description: "d", Version: "1.0.0",
			Source: aientity.SkillSourceCustom, Status: aientity.SkillStatusPublished,
		}
		skill.FillBaseInfo(nil)
		require.NoError(t, skillRepo.Insert(ctx, skill))

		gotSkill, err := skillRepo.SelectByCode(ctx, "pg-skill")
		require.NoError(t, err)
		require.Equal(t, skill.Id, gotSkill.Id)
		require.Equal(t, "PG Skill", gotSkill.Name)

		published, err := skillRepo.SelectByStatus(ctx, aientity.SkillStatusPublished)
		require.NoError(t, err)
		require.NotEmpty(t, published)

		res1 := &aientity.SkillResource{SkillId: skill.Id, Path: "SKILL.md", Content: "instructions", Size: 12}
		res1.FillBaseInfo(nil)
		require.NoError(t, skillResRepo.Insert(ctx, res1))
		res2 := &aientity.SkillResource{SkillId: skill.Id, Path: "references/a.md", Content: "ref", Size: 3}
		res2.FillBaseInfo(nil)
		require.NoError(t, skillResRepo.Insert(ctx, res2))

		gotRes, err := skillResRepo.SelectBySkillIdAndPath(ctx, skill.Id, "SKILL.md")
		require.NoError(t, err)
		require.Equal(t, "instructions", gotRes.Content)

		resList, err := skillResRepo.SelectBySkillId(ctx, skill.Id)
		require.NoError(t, err)
		require.Len(t, resList, 2)
		paths := map[string]bool{}
		for _, it := range resList {
			paths[it.Path] = true
		}
		require.True(t, paths["SKILL.md"] && paths["references/a.md"])

		require.NoError(t, skillResRepo.DeleteBySkillId(ctx, skill.Id))
		resList, err = skillResRepo.SelectBySkillId(ctx, skill.Id)
		require.NoError(t, err)
		require.Empty(t, resList)

		plugin := &aientity.PluginInstance{
			Code: "pg-plugin", PluginType: aientity.PluginTypeMcp, Name: "PG Plugin",
			Config: `{"url":"http://127.0.0.1:9000"}`, Enabled: 1,
		}
		plugin.FillBaseInfo(nil)
		require.NoError(t, pluginRepo.Insert(ctx, plugin))

		gotPlugin, err := pluginRepo.SelectByCode(ctx, "pg-plugin")
		require.NoError(t, err)
		require.Equal(t, "PG Plugin", gotPlugin.Name)

		enabled, err := pluginRepo.SelectEnabledByType(ctx, aientity.PluginTypeMcp)
		require.NoError(t, err)
		require.Len(t, enabled, 1)
		require.Equal(t, plugin.Id, enabled[0].Id)
	})

	t.Run("agentops", func(t *testing.T) {
		runRepo := ioc.Get[agentopsrepo.Run]()
		taskRepo := ioc.Get[agentopsrepo.AgentTask]()
		triggerRepo := ioc.Get[agentopsrepo.Trigger]()
		proposalRepo := ioc.Get[agentopsrepo.Proposal]()

		run1 := &agentopsentity.Run{
			RunNo: "pg-run-1", TriggerType: agentopsentity.TriggerTypeManual, TriggerRef: "ref-1",
			ProfileId: "diagnostician", Title: "PG Run", Status: agentopsentity.RunStatusQueued,
			OwnerAccountId: 1, IdempotencyKey: "idem-pg-1",
		}
		run1.FillBaseInfo(nil)
		require.NoError(t, runRepo.Insert(ctx, run1))
		require.NotZero(t, run1.Id)

		// 幂等键冲突时 InsertIfAbsent 静默跳过（PostgreSQL ON CONFLICT DO NOTHING）
		dup := &agentopsentity.Run{
			RunNo: "pg-run-dup", TriggerType: agentopsentity.TriggerTypeManual, TriggerRef: "ref-1",
			ProfileId: "diagnostician", Title: "Dup", Status: agentopsentity.RunStatusQueued,
			OwnerAccountId: 1, IdempotencyKey: "idem-pg-1",
		}
		dup.FillBaseInfo(nil)
		require.NoError(t, runRepo.InsertIfAbsent(ctx, dup, "idempotency_key"))
		require.Zero(t, dup.Id, "冲突跳过不应回填已有行主键")

		gotByKey, err := runRepo.GetByIdempotencyKey(ctx, "idem-pg-1")
		require.NoError(t, err)
		require.Equal(t, run1.Id, gotByKey.Id)

		active, err := runRepo.ExistsActiveByTriggerRef(ctx, agentopsentity.TriggerTypeManual, "ref-1")
		require.NoError(t, err)
		require.True(t, active)

		startedAt := time.Now()
		claimed, err := runRepo.ClaimNextQueued(ctx, startedAt, "instance-pg")
		require.NoError(t, err)
		require.NotNil(t, claimed)
		require.Equal(t, run1.Id, claimed.Id)
		require.Equal(t, agentopsentity.RunStatusRunning, claimed.Status)
		require.Equal(t, "instance-pg", claimed.RunnerInstance)
		require.NotNil(t, claimed.StartedAt)

		noneLeft, err := runRepo.ClaimNextQueued(ctx, startedAt, "instance-pg")
		require.NoError(t, err)
		require.Nil(t, noneLeft)

		newTerminalRun := func(no, status string, cost, prompt, completion int64) *agentopsentity.Run {
			finished := time.Now()
			run := &agentopsentity.Run{
				RunNo: no, TriggerType: agentopsentity.TriggerTypeManual, TriggerRef: "ref-2",
				ProfileId: "diagnostician", Title: "Terminal", Status: status,
				OwnerAccountId: 1, IdempotencyKey: "idem-" + no,
				FinishedAt: &finished, CostMs: cost,
				PromptTokens: prompt, CompletionTokens: completion, TotalTokens: prompt + completion,
			}
			run.FillBaseInfo(nil)
			return run
		}
		require.NoError(t, runRepo.Insert(ctx, newTerminalRun("pg-run-2", agentopsentity.RunStatusSucceeded, 1000, 100, 50)))
		require.NoError(t, runRepo.Insert(ctx, newTerminalRun("pg-run-3", agentopsentity.RunStatusFailed, 500, 20, 10)))
		require.NoError(t, runRepo.Insert(ctx, newTerminalRun("pg-run-4", agentopsentity.RunStatusCanceled, 0, 0, 0)))

		// 分页按状态 / 触发类型过滤
		runPage, err := runRepo.GetPageList(ctx, &agentopsentity.Run{
			TriggerType: agentopsentity.TriggerTypeManual, Status: agentopsentity.RunStatusSucceeded,
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, runPage.Total)
		require.Equal(t, "pg-run-2", runPage.List[0].RunNo)

		// 聚合 SQL：COUNT/SUM/COALESCE/AVG(CASE WHEN) 在 PostgreSQL 下类型与数值一致
		agg, err := runRepo.Aggregate(ctx, time.Time{})
		require.NoError(t, err)
		require.EqualValues(t, 4, agg.Total)
		require.EqualValues(t, 120, agg.PromptTokens)
		require.EqualValues(t, 60, agg.CompletionTokens)
		require.EqualValues(t, 180, agg.TotalTokens)
		require.InDelta(t, 750, agg.AvgCostMs, 0.01)

		statusCounts, err := runRepo.CountGroupedByStatus(ctx, time.Time{})
		require.NoError(t, err)
		require.EqualValues(t, 1, statusCounts[agentopsentity.RunStatusRunning])
		require.EqualValues(t, 1, statusCounts[agentopsentity.RunStatusSucceeded])
		require.EqualValues(t, 1, statusCounts[agentopsentity.RunStatusFailed])
		require.EqualValues(t, 1, statusCounts[agentopsentity.RunStatusCanceled])

		task := &agentopsentity.AgentTask{
			Name: "PG Cron Task", Key: "pg-task-key", Instruction: "check health", Cron: "0 * * * *",
			ProfileId: "diagnostician", OwnerAccountId: 1, Status: agentopsentity.AgentTaskStatusEnable,
			OwnerUsername: "admin", Remark: "task remark",
		}
		task.FillBaseInfo(nil)
		require.NoError(t, taskRepo.Insert(ctx, task))

		gotTask := new(agentopsentity.AgentTask)
		require.NoError(t, db.First(gotTask, task.Id).Error)
		require.Equal(t, "admin", gotTask.OwnerUsername, "AfterFind 必须从 extra 还原 ownerUsername")
		require.Equal(t, "task remark", gotTask.Remark)

		taskPage, err := taskRepo.GetPageList(ctx, &agentopsentity.AgentTask{Name: "pg cron"}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, taskPage.Total)
		require.Equal(t, "admin", taskPage.List[0].OwnerUsername)

		trigger := &agentopsentity.Trigger{
			Name: "PG Trigger", SourceType: "webhook", WebhookToken: "tok-pg",
			OwnerAccountId: 1, Enabled: agentopsentity.TriggerEnabled, OwnerUsername: "admin",
		}
		trigger.FillBaseInfo(nil)
		require.NoError(t, triggerRepo.Insert(ctx, trigger))

		gotTrigger, err := triggerRepo.GetByWebhookToken(ctx, "tok-pg")
		require.NoError(t, err)
		require.Equal(t, trigger.Id, gotTrigger.Id)

		enabledTriggers, err := triggerRepo.ListEnabledBySource(ctx, "webhook")
		require.NoError(t, err)
		require.Len(t, enabledTriggers, 1)

		triggerPage, err := triggerRepo.GetPageList(ctx, &agentopsentity.Trigger{Name: "PG TRIG"}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, triggerPage.Total)

		proposal := &agentopsentity.Proposal{
			Title: "PG Proposal", Action: "restart_service", Params: `{"service":"web"}`,
			Risk: "low", Status: "pending", OwnerAccountId: 1, ProcInstId: 77, ProcDefId: 5,
			OwnerUsername: "admin",
		}
		proposal.FillBaseInfo(nil)
		require.NoError(t, proposalRepo.Insert(ctx, proposal))

		gotProposal, err := proposalRepo.GetByProcInstId(ctx, 77)
		require.NoError(t, err)
		require.Equal(t, proposal.Id, gotProposal.Id)

		proposalPage, err := proposalRepo.GetPageList(ctx, &agentopsentity.Proposal{
			Title: "pg prop", Status: "pending", ProcInstId: 77,
		}, model.PageParam{PageNum: 1, PageSize: 10})
		require.NoError(t, err)
		require.EqualValues(t, 1, proposalPage.Total)

		// 并发认领：多 worker 同时抢 queued 运行，每一条只能被认领一次
		const (
			concurrentRuns   = 5
			concurrentWorker = 10
		)
		for i := 0; i < concurrentRuns; i++ {
			run := &agentopsentity.Run{
				RunNo: fmt.Sprintf("pg-conc-%d", i), TriggerType: agentopsentity.TriggerTypeManual,
				TriggerRef: fmt.Sprintf("conc-ref-%d", i), ProfileId: "diagnostician",
				Title: "Concurrent", Status: agentopsentity.RunStatusQueued, OwnerAccountId: 1,
				IdempotencyKey: fmt.Sprintf("idem-conc-%d", i),
			}
			run.FillBaseInfo(nil)
			require.NoError(t, runRepo.Insert(ctx, run))
		}

		claimedCh := make(chan uint64, concurrentRuns*concurrentWorker)
		var wg sync.WaitGroup
		for w := 0; w < concurrentWorker; w++ {
			wg.Add(1)
			go func(worker int) {
				defer wg.Done()
				for attempt := 0; attempt < 30; attempt++ {
					claimed, err := runRepo.ClaimNextQueued(ctx, time.Now(), fmt.Sprintf("worker-%d", worker))
					if err != nil {
						t.Errorf("claim failed: %v", err)
						return
					}
					if claimed != nil {
						claimedCh <- claimed.Id
					}
				}
			}(w)
		}
		wg.Wait()
		close(claimedCh)

		claimedCount := map[uint64]int{}
		totalClaims := 0
		for id := range claimedCh {
			claimedCount[id]++
			totalClaims++
		}
		require.Equal(t, concurrentRuns, totalClaims, "每条 queued 运行应恰好被认领一次")
		require.Len(t, claimedCount, concurrentRuns)

		// 并发幂等插入：同 idempotency_key 竞争时只能成功一条
		const racers = 8
		raceKey := "idem-pg-race"
		results := make(chan uint64, racers)
		var raceWg sync.WaitGroup
		for i := 0; i < racers; i++ {
			raceWg.Add(1)
			go func(idx int) {
				defer raceWg.Done()
				run := &agentopsentity.Run{
					RunNo: fmt.Sprintf("pg-race-%d", idx), TriggerType: agentopsentity.TriggerTypeManual,
					ProfileId: "diagnostician", Title: "Race", Status: agentopsentity.RunStatusQueued,
					OwnerAccountId: 1, IdempotencyKey: raceKey,
				}
				run.FillBaseInfo(nil)
				if err := runRepo.InsertIfAbsent(ctx, run, "idempotency_key"); err != nil {
					t.Errorf("insert if absent failed: %v", err)
					return
				}
				results <- run.Id
			}(i)
		}
		raceWg.Wait()
		close(results)

		inserted := 0
		for id := range results {
			if id != 0 {
				inserted++
			}
		}
		require.Equal(t, 1, inserted, "并发幂等插入只能有一条回填主键")
		var raceRows int64
		require.NoError(t, db.Model(&agentopsentity.Run{}).
			Where("idempotency_key = ?", raceKey).Count(&raceRows).Error)
		require.EqualValues(t, 1, raceRows)
	})
}
