// Package aicapability defines provider-neutral AI capability contracts.
package aicapability

type Capability string

const (
	CapabilityProductEnrichText         Capability = "productenrich.text_understanding"
	CapabilityAIWorkbenchChatPlanning   Capability = "aiworkbench.chat_planning"
	CapabilityProductImageAnalysis      Capability = "product.image.analysis"
	CapabilityPlatformModelVerification Capability = "platform.model.verification"
)

type Operation string

const (
	OperationProductAgentDecision      Operation = "product_agent_decision"
	OperationProductContentDecision    Operation = "product.content.decision"
	OperationListingMaterialsDecision  Operation = "listing.materials.decision"
	OperationProductResearchDecision   Operation = "product.research.decision"
	OperationProductSelectionDecision  Operation = "product.selection.decision"
	OperationShopDiagnosisDecision     Operation = "shop.operations-diagnosis.decision"
	OperationProductImageAnalysis      Operation = "product.image.analysis"
	OperationProductImagePlanning      Operation = "product.image.planning"
	OperationOwnProductIntake          Operation = "product.own.intake.generate"
	OperationAIWorkbenchChatPlan       Operation = "aiworkbench_chat_plan"
	OperationAIWorkbenchStoreRoute     Operation = "aiworkbench_store_route"
	OperationAIWorkbenchChatIntent     Operation = "aiworkbench_chat_intent"
	OperationAIWorkbenchChatImages     Operation = "aiworkbench_chat_image_question"
	OperationAIWorkbenchSkillAuthoring Operation = "aiworkbench_skill_authoring"
	OperationAIWorkbenchProjectPlan    Operation = "aiworkbench_project_plan"
	OperationPlatformModelVerification Operation = "platform.model.verification"
)
