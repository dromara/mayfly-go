---
trigger: always_on
---

# API 层规范

## Handler 标准结构

```go
type Db struct {
    dbApp  application.Db `inject:"T"`
    tagApp tagapp.TagTree `inject:"T"`
}

// @router /api/dbs [get]
func (d *Db) Dbs(rc *req.Ctx) {
    queryCond := req.BindQuery[entity.DbQuery](rc)  // 1. 绑定参数
    loginAccount := rc.GetLoginAccount()            // 2. 获取上下文
    result, err := d.dbApp.GetPageList(queryCond)   // 3. 调用应用层
    biz.ErrIsNil(err)                               // 4. 断言错误（仅API层）
    rc.ResData = result                             // 5. 返回结果
}
```

## 路由配置

```go
func (d *Db) ReqConfs() *req.Confs {
    return req.NewConfs("/dbs",
        req.NewGet("", d.Dbs),
        req.NewPost("", d.Save).Log(req.NewLogSaveI(imsg.LogDbSave)),
        req.NewDelete(":dbId", d.DeleteDb).Log(req.NewLogSaveI(imsg.LogDbDelete)),
    )
}
```

## 响应结构

`rc.ResData` 承载的"开关/状态"类响应必须是**具名结构体或 VO**，禁止用裸标量：

```go
// ✅ 前端按 { enabled: boolean } 消费，字段名就是契约
rc.ResData = &vo.LdapEnabled{Enabled: ldapLoginConfig.Enable}

// 🚫 裸布尔：前端只能读到 true.enabled === undefined（falsy），功能被静默关闭
rc.ResData = ldapLoginConfig.Enable
```

判据：响应体若是裸标量，前端声明的任何字段都恒取不到，且 tsc/eslint/build 全绿、HTTP 恒 200。
`/auth/ldap/enabled` 曾直接返回裸布尔，导致登录页「LDAP 登录」勾选框永不渲染、域账号登录
全部落到本地账号接口。改完接口跑 `make api-contract` 复核（`scripts/api-contract-audit`，
覆盖 `**/api.ts` 与 `common/openApi.ts` 两类声明）。

## 断言边界

**✅ API 层可用断言**：

```go
func (d *Db) Save(rc *req.Ctx) {
    form := req.BindFormAndValid[form.DbForm](rc)
    biz.IsTrue(form.InstanceId > 0, "实例ID不能为空")
    biz.ErrIsNil(d.dbApp.SaveDb(rc, &entity.Db{Name: form.Name}))
    rc.ResData = "保存成功"
}
```

**🚫 Application 层禁止断言，必须返回 error**：

```go
func (d *dbAppImpl) SaveDb(ctx context.Context, db *entity.Db) error {
    if db.Name == "" {
        return errorx.NewBiz("名称不能为空")
    }
    return d.Save(ctx, db)
}
```
