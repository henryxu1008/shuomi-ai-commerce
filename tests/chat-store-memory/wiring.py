"""Virtual stand-in for the few compiled integration points. No on-disk edits.
Every hook fails shut when its source anchor changes in this revision.
"""

HTTP = "internal/app/httpapi/"
DOMAIN = "internal/aiworkbench/"
PG = "internal/integration/persistence/aiworkbench/"
MODEL = "internal/integration/agent/einomodel/model.go"


def connect(root):
    source = {}

    def replace(file, old, new):
        if file not in source:
            source[file] = (root / file).read_text(encoding="utf-8")
        if source[file].count(old) != 1:
            raise ValueError(f"Verify base {file}: {old!r}")
        source[file] = source[file].replace(old, new, 1)

    def after(file, anchor, insertion):
        replace(file, anchor, anchor + insertion)

    def before(file, anchor, insertion):
        replace(file, anchor, insertion + anchor)

    # Optional references are appended to both digests. With no reference the
    # original JSON representation and route are unchanged.
    after(DOMAIN + "contracts.go", "KnowledgeBaseID         string\n",
          '\tTitlePreference *TitleRef `json:",omitempty"`\n')
    after(DOMAIN + "business_scope.go", 'DirectCopyHistoryV1     string `json:",omitempty"`\n',
          '\tTitlePreference *FrozenTitle `json:",omitempty"`\n')
    after(DOMAIN + "business_scope.go", "func (f FrozenScope) Validate() error {\n",
          """    if t:=f.TitlePreference; t!=nil && (!t.Ref.Valid() || !ValidTitleStyle(t.Style) || !f.HasTitleStore()) {
        return ErrInvalid
    }
""")
    after(DOMAIN+"selection.go","func (m MessageInput) ValidSelection() bool {\n",
          "    if !m.acceptsTitleRef() {return false}\n")
    after(DOMAIN+"selection.go","func (c PlanningCommand) validDirectHistory() bool {\n",
          """    if f:=c.FrozenScope; f!=nil && f.TitlePreference!=nil {
        sel, ok:=c.WorkScope.DirectSelection()
        if !ok || !sel.TitleOnly() || c.WorkScope.TaskSelection.Subject.Kind!="own_product" ||
            c.WorkScope.DirectContentVersion!=DirectContentVersion || !f.StoreChoice.Matches(c.WorkScope.StoreChoice) ||
            !f.HasTitleStore() || f.Validate()!=nil {return false}
    }
""")
    inp = DOMAIN+"product_task_context.go"
    after(inp, "import (\n", '\t"context"\n')
    after(inp, "type ProductTaskContext struct {\n",
          '\tNeedsTitleLease bool `json:"-"`\n\tAcquireTitleLease func(context.Context)(func(),error) `json:"-"`\n')
    after(inp, "input := ProductTaskContext{ScopeModelInput: f.EffectiveModelInput()}\n",
          """    if f.TitlePreference!=nil {
        input.NeedsTitleLease=true
        input.UserRequirements=append(input.UserRequirements,f.TitlePreference.defaultHint())
    }
""")
    route = HTTP+"ai_workbench_routes.go"
    after(route,"type workbenchMessageBody struct {\n",
          '\tTitlePreference *aiworkbench.TitleRef `json:"titlePreference,omitempty"`\n')
    before(route,'if _, present := keys["requestedSellingPointPosition"];',
          'if _, present := keys["titlePreference"]; present && message.TitlePreference == nil {return aiworkbench.ErrInvalid}\n\t\t')
    before(route, 'if message, ok := target.(*workbenchMessageBody); ok {',
           """if q,ok:=target.(*shopReceiptQuery);ok {
        var keys map[string]json.RawMessage
        if json.Unmarshal(raw,&keys)!=nil {return aiworkbench.ErrInvalid}
        if _,present:=keys["taskId"];present && !acquisitionHTTPUUID(q.TaskID) {return aiworkbench.ErrInvalid}
    }
    if change,ok:=target.(*shopTitleRequest);ok {
        var keys map[string]json.RawMessage
        if json.Unmarshal(raw,&keys)!=nil {return aiworkbench.ErrInvalid}
        if change.Action=="read" && len(keys)!=2 || change.Action=="forget" && len(keys)!=4 ||
            change.Action=="save" && len(keys)!=5 {return aiworkbench.ErrInvalid}
    }
    """)
    after(route, "return aiworkbench.MessageInput{PlainReply: b.PlainReply,",
          " TitlePreference:b.TitlePreference,")
    before(route,'{"PATCH", workbenchChatBase + "/:conversation_id", authz.PermissionWorkbenchChatUse, "metadata",',
           '{"POST",workbenchChatBase+"/:conversation_id/title-preference",authz.PermissionWorkbenchChatUse,"title-preference",15*time.Second},\n\t\t')
    before(route,'case "message":','case "title-preference":\n                    a.titlePreference(c,ctx,scope)\n                ')
    before(route,'{"PATCH", workbenchChatBase + "/:conversation_id", authz.PermissionWorkbenchChatUse, "metadata",',
           '{"POST",workbenchChatBase+"/:conversation_id/shop-title-tasks",authz.PermissionWorkbenchTaskRead,"shop-title-tasks",15*time.Second},\n\t\t')
    before(route,'case "message":','case "shop-title-tasks":\n                    a.shopTitleTasks(c,ctx,scope)\n                ')
    app=HTTP+"ai_workbench_application.go"
    after(app, "type aiWorkbenchApplication struct {\n", "\tshopMemory bool\n\tonTitleQuote func(aiworkbench.ProductTaskContext)\n\tonShopLease func(bool)\n")
    after(app, "frozen = scope\n",
          """        if scope.TitlePreference!=nil {
            if err:=x.workbench.freezeTitle(ctx,&frozen,scope.TitlePreference.Ref);err!=nil {
                return aiworkbench.PreparedTask{},err
            }
        }
""")
    direct=HTTP+"ai_workbench_direct_content.go"
    before(direct, "workContext := scope.ProductTaskInput([]aiworkbench.Message{{Author: aiworkbench.AuthorUser, Content: input.Content}})",
           """if input.TitlePreference!=nil {
        if projectStep || verifying || confirmedChat || binding.ContextKind!="own_product" ||
            ctx.Value(contentVerificationMessageKey{})!=nil || !selection.TitleOnly() {return nil,aiworkbench.ErrInvalid}
        if err:=p.workbench.freezeTitle(ctx,scope,*input.TitlePreference);err!=nil{return nil,err}
    }
    """)
    before(PG+"store.go", "scopeJSON, err = json.Marshal(f)",
           """if err:=lockTitle(tx,*f,input.TitlePreference);err!=nil {
                return &aiworkbench.MessageNotAcceptedError{Cause:err}
            }
            """)
    # Register an authority closure only from the original send-context branch.
    after(HTTP+"product_content_workbench.go",
          """if err != nil || activeBinding != binding {
					return nil, aiworkbench.ErrRevisionMismatch
				}""",
          """
                if f:=command.FrozenScope; f!=nil && f.TitlePreference!=nil {
                    if !command.DirectContentAccepted() || field!=nil || task.ScheduledOccurrenceID!="" ||
                       !request.ContentSelection.TitleOnly() {return nil,agent.ErrUnavailable}
                    work.AcquireTitleLease=w.titleLease(*f)
                    input=work
                }""")
    before(MODEL, "if !in.WorkbenchContextRef.Absent() {\n\t\t\tif m.workbench == nil {\n\t\t\t\treturn nil, agent.ErrUnavailable",
           "var acquireTitle func(context.Context) (func(), error)\n\t\t")
    after(MODEL, """if p.directContent && !matchesDirectContentSelection(work, in.ContentSelection) {
				return nil, agent.ErrUnavailable
			}""",
          """
            if value,ok:=work.(aiworkbench.ProductTaskContext);ok && (value.NeedsTitleLease || value.AcquireTitleLease!=nil) {
                if !value.NeedsTitleLease || value.AcquireTitleLease==nil || !p.directContent || p.skill!=nil || p.knowledge!=nil || m.materials || m.selection ||
                    m.research || m.diagnosis || !in.ContentSelection.TitleOnly() {return nil,agent.ErrUnavailable}
                acquireTitle = value.AcquireTitleLease
            }""")
    before(MODEL,"return releaseSkill, nil",
           "if acquireTitle!=nil {return acquireTitle(gateCtx)}\n\t\t\t")
    after(HTTP+"ai_workbench_bailian_daily_test.go", "func directContentFixtureCandidate(t *testing.T, input string) string {",
          '\n    if t.Name()=="TestUnifiedSavedProductContentHTTPMemorySpike" {shopWire.Store(input);if shopSyntheticInterrupt.Load() {return `{"Kind":"interrupt","Unresolved":["请确认商品材质。"]}`}}')
    after(direct, "workContext.DirectContentSelection = &selection",
          '\n    if p.workbench.onTitleQuote!=nil {p.workbench.onTitleQuote(workContext)}')
    after(HTTP+"product_review_integration_test.go", "type titleGrants struct {\n",
          "\tshopRejoined atomic.Bool\n")
    replace(HTTP+"product_agent_integration_test.go", "if g.replacement != nil && g.replacement.Load() {",
            "if g.base.shopRejoined.Load() || g.replacement != nil && g.replacement.Load() {")
    before(HTTP+"ai_workbench_bailian_daily_test.go","answer = directContentFixtureCandidate(t, wire.Input)",
           'if t.Name()=="TestUnifiedSavedProductContentHTTPMemorySpike" && shopSyntheticDisconnect.Load() {return nil, io.ErrUnexpectedEOF}\n            ')
    return source
