package config

// ImageAgentConfig owns the durable runtime settings consumed by ImageAgent.
type ImageAgentConfig struct {
	// Derived only from the application profile. Worker admission still has to match independently.
	ArtworkOrganization          string                           `json:"-" yaml:"-" mapstructure:"-"`
	RestrictedOrganization       string                           `json:"-" yaml:"-" mapstructure:"-"`
	DeliveryStorage              *ImageAgentArtifactStoreS3Config `mapstructure:"deliveryStorage" yaml:"deliveryStorage"`
	DeliveryTaskStartEnabled     bool                             `mapstructure:"deliveryTaskStartEnabled" yaml:"deliveryTaskStartEnabled"`
	DeliveryBatchEnabled         bool                             `mapstructure:"deliveryBatchEnabled" yaml:"deliveryBatchEnabled"`
	ChatGalleryStoryboardEnabled bool                             `mapstructure:"chatGalleryStoryboardEnabled" yaml:"chatGalleryStoryboardEnabled"`
	ChatGalleryDeliveryEnabled   bool                             `mapstructure:"chatGalleryDeliveryEnabled" yaml:"chatGalleryDeliveryEnabled"`
	Generation                   ImageAgentGenerationConfig       `mapstructure:"generation" yaml:"generation"`
	Admission                    ImageAgentAdmissionConfig        `mapstructure:"admission" yaml:"admission"`
	ArtifactStore                ImageAgentArtifactStoreConfig    `mapstructure:"artifactStore" yaml:"artifactStore"`
}

// Generation contains only an explicit admission ceiling, never a customer price.
// Every charge comes from the shared official tariff and the original ledger.
type ImageAgentGenerationConfig struct {
	// This per-image ceiling applies only to explicit capability bindings.
	AbilityMaximumMicropoints     int64  `mapstructure:"abilityMaximumMicropoints" yaml:"abilityMaximumMicropoints" json:"abilityMaximumMicropoints,string,omitempty"`
	OwnedOpenAIOrganization       string `mapstructure:"ownedOpenAIOrganization" yaml:"ownedOpenAIOrganization" json:"ownedOpenAIOrganization,omitempty"`
	Enabled                       bool   `mapstructure:"enabled" yaml:"enabled" json:"enabled"`
	UnitVersion                   string `mapstructure:"unitVersion" yaml:"unitVersion" json:"unitVersion"`
	MaximumMicropoints            int64  `mapstructure:"maximumMicropoints" yaml:"maximumMicropoints" json:"maximumMicropoints,string"`
	OwnedToAPIsProductImage       bool   `mapstructure:"ownedToapisProductImage" yaml:"ownedToapisProductImage" json:"ownedToapisProductImage,omitempty"`
	OwnedGRSaiProductImage        bool   `mapstructure:"ownedGrsaiProductImage" yaml:"ownedGrsaiProductImage" json:"ownedGrsaiProductImage,omitempty"`
	PlatformDefaultProductImage   bool   `mapstructure:"platformDefaultProductImage" yaml:"platformDefaultProductImage" json:"platformDefaultProductImage,omitempty"`
	PlatformImageActualUsageDebit bool   `mapstructure:"platformImageActualUsageDebit" yaml:"platformImageActualUsageDebit" json:"platformImageActualUsageDebit,omitempty"`
}

func (c ImageAgentGenerationConfig) Configured() bool {
	if c.AbilityMaximumMicropoints < 0 || c.AbilityMaximumMicropoints > 70_000_000 {
		return false
	}
	if c.OwnedOpenAIOrganization != "" {
		return c.Enabled && c.UnitVersion == "provider-image-count-v1" && c.MaximumMicropoints == 0 && !c.PlatformDefaultProductImage && !c.PlatformImageActualUsageDebit && !c.OwnedGRSaiProductImage && !c.OwnedToAPIsProductImage
	}
	return c.Enabled && c.UnitVersion == "ai-micropoint-v1" && c.MaximumMicropoints > 0
}

// ImageAgentAdmissionConfig is the explicit tenant boundary for provider work.
// Route permissions identify the caller; this gate identifies eligible tenants.
type ImageAgentAdmissionConfig struct {
	Enabled          bool     `mapstructure:"enabled" yaml:"enabled"`
	AllowedTenantIDs []string `mapstructure:"allowedTenantIDs" yaml:"allowedTenantIDs"`
}

type ImageAgentArtifactStoreConfig struct {
	Enabled                    bool                            `mapstructure:"enabled" yaml:"enabled"`
	Provider                   string                          `mapstructure:"provider" yaml:"provider"`
	PublicBase                 string                          `mapstructure:"publicBase" yaml:"publicBase"`
	IsolatedTrialGeneratedURLs bool                            `mapstructure:"isolatedTrialGeneratedURLs" yaml:"isolatedTrialGeneratedURLs"`
	S3                         ImageAgentArtifactStoreS3Config `mapstructure:"s3" yaml:"s3"`
}

type ImageAgentArtifactStoreS3Config struct {
	CapacityIdentityProvider             string `mapstructure:"capacityIdentityProvider" yaml:"capacityIdentityProvider"`
	CapacityMinIODeploymentID            string `mapstructure:"capacityMinIODeploymentID" yaml:"capacityMinIODeploymentID"`
	Bucket                               string `mapstructure:"bucket" yaml:"bucket"`
	Region                               string `mapstructure:"region" yaml:"region"`
	Endpoint                             string `mapstructure:"endpoint" yaml:"endpoint"`
	AccessKeyID                          string `mapstructure:"accessKeyID" yaml:"accessKeyID"`
	SecretAccessKey                      string `mapstructure:"secretAccessKey" yaml:"secretAccessKey"`
	UsePathStyle                         bool   `mapstructure:"usePathStyle" yaml:"usePathStyle"`
	ArtifactMode                         string `mapstructure:"artifactMode" yaml:"artifactMode"`
	COSImmutableNonVersionedBucketPolicy bool   `mapstructure:"cosImmutableNonVersionedBucketPolicy" yaml:"cosImmutableNonVersionedBucketPolicy"`
}
