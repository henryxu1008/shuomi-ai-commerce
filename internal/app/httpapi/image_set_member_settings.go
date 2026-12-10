package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type imageMemberConfigurationReader interface {
	ReadAgent(context.Context, agent.Scope, string) (agentconfig.OrganizationAgent, error)
	ReadExecutionMode(context.Context, agent.ExecutionIdentity, agentconfig.ResolvedModeSubject) (agentconfig.ExecutionModeRecord, error)
	ReadTemplate(context.Context, agent.Scope, string, string, uint64) (agentconfig.Template, error)
	ActiveProductImageTemplates(context.Context, agent.Scope, string) ([]agentconfig.Template, string, error)
}

func (a *fullImageApplication) memberSettings(c *gin.Context, ctx context.Context, exec imageagent.ExecutionIdentity, kind imageagent.ImageSourceContextKind, action string) {
	if !emptyAcquisitionImageBody(c) {
		return
	}
	query, hasCursor := c.GetQueryArray("cursor")
	if hasCursor && (action != "member-templates" || len(query) != 1 || !agentconfig.UUID(query[0])) {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	for key, values := range c.Request.URL.Query() {
		if len(values) != 1 || key != "cursor" && key != "effectiveCatalogVersion" && key != "applyReceiptId" {
			writeFullImageError(c, imageagent.ErrValidation, false)
			return
		}
	}
	version, versionErr := fullImageCatalogVersion(c.Query("effectiveCatalogVersion"))
	if versionErr != nil {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	apply := c.Query("applyReceiptId")
	if apply != "" && (!acquisitionHTTPUUID(apply) || version == 0) {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	if a.memberSettingsAccess == nil || a.memberConfiguration == nil || a.readSources == nil {
		writeFullImageError(c, imageagent.ErrCommandBlocked, false)
		return
	}
	scope := collection.Scope{OrganizationID: exec.TenantID, ActorID: exec.UserID, MemberID: exec.MemberID}
	if accessErr := a.memberSettingsAccess(ctx, scope); accessErr != nil {
		writeFullImageError(c, accessErr, false)
		return
	}
	source, sourceErr := a.readSources.ReadImageSetSource(ctx, exec, imageagent.PrepareImageSetInput{
		ContextKind: kind, ContextID: exec.BusinessTaskID,
		Target:                  imageagent.ImageTargetSelection{Platform: "product"},
		EffectiveCatalogVersion: version, ApplyReceiptID: apply, DescribeOriginalSource: true,
	})
	if sourceErr != nil {
		writeFullImageError(c, sourceErr, false)
		return
	}
	if !source.OwnProduct || source.Source.ContextKind != kind || source.Source.OperationID != exec.BusinessTaskID {
		writeFullImageError(c, agentconfig.ErrForbidden, false)
		return
	}
	response, readErr := readImageMemberConfiguration(ctx, a.memberConfiguration, exec, kind, action, c.Query("cursor"))
	if readErr != nil {
		writeFullImageError(c, readErr, false)
		return
	}
	c.JSON(http.StatusOK, response)
}

func readImageMemberConfiguration(ctx context.Context, reader imageMemberConfigurationReader, exec imageagent.ExecutionIdentity, kind imageagent.ImageSourceContextKind, action, cursor string) (gin.H, error) {
	scope := agent.Scope{OrganizationID: exec.TenantID, ActorID: exec.UserID}
	configured, err := reader.ReadAgent(ctx, scope, agentconfig.ImageAgentID)
	if errors.Is(err, agentconfig.ErrNotFound) {
		configured.Activation = "NOT_ENABLED"
	} else if err != nil {
		return nil, err
	}
	response := gin.H{"contextKind": kind, "contextId": exec.BusinessTaskID}
	if action == "member-settings" {
		response["activation"] = configured.Activation
		if configured.Activation != "ENABLED" {
			return response, nil
		}
		mode, err := reader.ReadExecutionMode(ctx,
			agent.ExecutionIdentity{OrganizationID: exec.TenantID, ActorID: exec.UserID, MemberID: exec.MemberID},
			agentconfig.ResolvedModeSubject{
				Subject:    agentconfig.ModeSubject{Kind: agentconfig.RegisteredAgentSubject, ID: agentconfig.ImageAgentID},
				Definition: commercetool.AgentRef{ID: agentconfig.ImageAgentID, Version: agentconfig.ImageAgentVersion},
			})
		if err != nil {
			return nil, err
		}
		response["mode"] = gin.H{"mode": mode.Mode, "revision": mode.Revision}
		return response, nil
	}
	if configured.Activation != "ENABLED" {
		return nil, agentconfig.ErrNotEnabled
	}
	if action == "member-templates" {
		templates, next, err := reader.ActiveProductImageTemplates(ctx, scope, cursor)
		if err != nil {
			return nil, err
		}
		response["items"], response["nextCursor"] = templates, next
		return response, nil
	}

	response["template"] = nil
	if configured.DefaultTemplate == nil {
		return response, nil
	}
	ref := configured.DefaultTemplate
	version, err := agentconfig.ParseModeRevision(ref.Revision)
	if err != nil || version == 0 {
		return nil, agentconfig.ErrUnavailable
	}
	template, err := reader.ReadTemplate(ctx, scope, agentconfig.ImageAgentID, ref.TemplateID, version)
	if errors.Is(err, agentconfig.ErrNotFound) || errors.Is(err, agentconfig.ErrArchived) {
		return response, nil
	}
	if err != nil {
		return nil, err
	}
	if template.Lifecycle == "ACTIVE" && template.TargetPlatform == "product" {
		response["template"] = template
	}
	return response, nil
}
