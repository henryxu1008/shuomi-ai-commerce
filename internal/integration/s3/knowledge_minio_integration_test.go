//go:build integration

package s3

import (
	"context"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	madmin "github.com/minio/madmin-go/v3"
	"github.com/minio/minio-go/v7/pkg/credentials"
	dockercontainer "github.com/moby/moby/api/types/container"
	dockernetwork "github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"
	tc "github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/stretchr/testify/require"
)

// Reuse the shipped storage bootstrap and IAM policy, with synthetic test-only
// credentials. This verifies the actual runtime user, never the root user.
func knowledgeMinIORuntimeFixture(t *testing.T, capacity bool) (context.Context, ClientConfig) {
	return minIORuntimeFixture(t, capacity, "knowledge")
}

func minIORuntimeFixture(t *testing.T, capacity bool, module string) (context.Context, ClientConfig) {
	t.Helper()
	portNumber, rootSecret, runtimeSecret, policyPath := "9000", "/private", "/private", "/init/policy.json"
	if module == "ecoservices" {
		portNumber, rootSecret, runtimeSecret, policyPath = "9101", "/ecoservices-private", "/object-runtime", "/init/ecoservices-storage-policy.json"
	}
	ctx := context.Background()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	build := func(target string) tc.FromDockerfile {
		return tc.FromDockerfile{Context: filepath.Join(root, "deployments/docker/account-compose"), Dockerfile: "Dockerfile.knowledge-storage", BuildOptionsModifier: func(options *dockerclient.ImageBuildOptions) { options.Target = target }}
	}
	// Optional images built from this same shipped Dockerfile avoid downloading
	// release binaries again in Docker's legacy testcontainers builder.
	imageSource := func(target string) (string, tc.FromDockerfile) {
		if image := os.Getenv("MINIO_TEST_" + strings.ToUpper(target) + "_IMAGE"); image != "" {
			return image, tc.FromDockerfile{}
		}
		return "", build(target)
	}
	serverImage, serverBuild := imageSource("server")
	clientImage, clientBuild := imageSource("client")
	var networkOptions []network.NetworkCustomizer
	if subnet := os.Getenv("MINIO_TEST_SUBNET"); subnet != "" {
		// Optional caller-checked test subnet when Docker's automatic pools are
		// exhausted; never remove or modify another task's retained networks.
		prefix, parseErr := netip.ParsePrefix(subnet)
		require.NoError(t, parseErr)
		networkOptions = append(networkOptions, network.WithIPAM(&dockernetwork.IPAM{Config: []dockernetwork.IPAMConfig{{Subnet: prefix}}}))
	}
	net, err := network.New(ctx, networkOptions...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = net.Remove(context.Background()) })
	server, err := tc.GenericContainer(ctx, tc.GenericContainerRequest{ContainerRequest: tc.ContainerRequest{
		Image: serverImage, FromDockerfile: serverBuild,
		Env: map[string]string{"MINIO_ROOT_USER": module + "_local_root", "MINIO_ROOT_PASSWORD": "isolated-minio-root-password"},
		Cmd: []string{"server", "/data", "--address", ":" + portNumber}, ExposedPorts: []string{portNumber + "/tcp"}, Networks: []string{net.Name}, NetworkAliases: map[string][]string{net.Name: {"knowledge-objects"}},
		WaitingFor: wait.ForHTTP("/minio/health/live").WithStartupTimeout(60 * time.Second),
	}, Started: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Terminate(context.Background()) })
	files := []tc.ContainerFile{
		{HostFilePath: filepath.Join(root, "deployments/docker/account-compose/private-storage-init.sh"), ContainerFilePath: "/init/storage-init.sh", FileMode: 0600},
		{HostFilePath: filepath.Join(root, "deployments/docker/account-compose/"+module+"-storage-policy.json"), ContainerFilePath: policyPath, FileMode: 0600},
		{Reader: strings.NewReader("isolated-minio-root-password"), ContainerFilePath: rootSecret + "/root-password", FileMode: 0600},
		{Reader: strings.NewReader("knowledge-runtime-test"), ContainerFilePath: runtimeSecret + "/access-key", FileMode: 0600},
		{Reader: strings.NewReader("isolated-minio-runtime-password"), ContainerFilePath: runtimeSecret + "/secret-key", FileMode: 0600},
	}
	entrypoint := []string{"/bin/sh", "/init/storage-init.sh", module}
	setupEnv := map[string]string{}
	if capacity {
		files = append(files,
			tc.ContainerFile{HostFilePath: filepath.Join(root, "deployments/docker/account-compose/"+module+"-capacity-read-policy.json"), ContainerFilePath: "/init/capacity-policy.json", FileMode: 0600},
			tc.ContainerFile{HostFilePath: filepath.Join(root, "deployments/docker/account-compose/capacity-storage-init.sh"), ContainerFilePath: "/init/capacity-storage-init.sh", FileMode: 0600})
		setupEnv["ACCOUNT_STORAGE_CAPACITY_ENABLED"] = "1"
		entrypoint = []string{"/bin/sh", "-ec", `mkdir -p /capacity-identity; exec /bin/sh /init/storage-init.sh "$1"`, "storage-init", module}
	}
	setupRequest := tc.ContainerRequest{
		Image: clientImage, FromDockerfile: clientBuild,
		Entrypoint: entrypoint, Env: setupEnv, Files: files, Networks: []string{net.Name}, WaitingFor: wait.ForExit().WithExitTimeout(30 * time.Second),
	}
	if module == "ecoservices" {
		setupRequest.Networks = nil
		setupRequest.HostConfigModifier = func(cfg *dockercontainer.HostConfig) {
			cfg.NetworkMode = dockercontainer.NetworkMode("container:" + server.GetContainerID())
		}
	}
	setup, err := tc.GenericContainer(ctx, tc.GenericContainerRequest{ContainerRequest: setupRequest, Started: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setup.Terminate(context.Background()) })
	state, err := setup.State(ctx)
	if err != nil || state.ExitCode != 0 {
		t.Fatalf("storage init failed: %v", err)
	}
	host, _ := server.Host(ctx)
	if host == "localhost" {
		host = "127.0.0.1"
	}
	port, _ := server.MappedPort(ctx, portNumber+"/tcp")
	return ctx, ClientConfig{Region: "us-east-1", Endpoint: "http://" + host + ":" + port.Port(), AccessKeyID: "knowledge-runtime-test", SecretAccessKey: "isolated-minio-runtime-password", UsePathStyle: true}
}

func TestKnowledgeMinIORuntimeMissingObjectAndImmutableRoundTrip(t *testing.T) {
	ctx, cfg := knowledgeMinIORuntimeFixture(t, false)
	client, err := NewKnowledgeClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	uploader := mustNewUploader(t, client, UploaderOptions{Bucket: "knowledge", ArtifactCapabilities: ArtifactStorageCapabilities{Mode: ArtifactStorageModeAWS}})
	store, err := NewKnowledgeStore(uploader)
	if err != nil {
		t.Fatal(err)
	}
	object := knowledge.Object{Key: "knowledge/test-revision/" + knowledge.Digest([]byte("hello")), SHA256: knowledge.Digest([]byte("hello")), ContentType: "text/plain", SizeBytes: 5, Data: []byte("hello")}
	missing, err := store.Inspect(ctx, object)
	if err != nil || missing.Exists {
		t.Fatalf("runtime must distinguish missing object before first upload: %+v %v", missing, err)
	}
	if err = store.PutImmutable(ctx, object); err != nil {
		t.Fatal(err)
	}
	if err = store.PutImmutable(ctx, object); err == nil {
		t.Fatal("immutable object overwritten")
	}
	got, err := store.Inspect(ctx, object)
	if err != nil || !got.Exists || got.SHA256 != object.SHA256 || got.SizeBytes != 5 {
		t.Fatalf("inspect saved object: %+v %v", got, err)
	}
	data, err := store.ReadBounded(ctx, object, 5)
	if err != nil || string(data) != "hello" {
		t.Fatalf("read saved object: %q %v", data, err)
	}
	outside := object
	outside.Key = "outside/test"
	if err = store.PutImmutable(ctx, outside); err == nil {
		t.Fatal("runtime wrote outside Knowledge prefix")
	}
	if _, err = client.DeleteObject(ctx, &awss3.DeleteObjectInput{Bucket: aws.String("knowledge"), Key: aws.String(object.Key)}); err == nil {
		t.Fatal("runtime deleted a Knowledge object")
	}
}

func TestLocalMinIOCapacityUsesNarrowRuntimeAndRealDeployment(t *testing.T) {
	ctx, cfg := knowledgeMinIORuntimeFixture(t, true)
	admin, err := madmin.NewWithOptions(strings.TrimPrefix(cfg.Endpoint, "http://"), &madmin.Options{Creds: credentials.NewStaticV4("knowledge_local_root", "isolated-minio-root-password", ""), Secure: false})
	require.NoError(t, err)
	info, err := admin.ServerInfo(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, info.DeploymentID)
	cfg.CapacityIdentityProvider, cfg.CapacityMinIODeploymentID = MinIOCapacityIdentityProvider, info.DeploymentID
	ns, err := ResolveCapacityNamespace(ctx, cfg, "knowledge", "aws")
	require.NoError(t, err)
	require.Len(t, ns, 64)
	require.NoError(t, VerifyEmptyCapacityPrefix(ctx, cfg, "knowledge", "knowledge/", "aws"))
	wrongPin := cfg
	wrongPin.CapacityMinIODeploymentID = trialDeploymentID
	_, err = ResolveCapacityNamespace(ctx, wrongPin, "knowledge", "aws")
	require.Error(t, err)
	cloud := cfg
	cloud.CapacityIdentityProvider, cloud.CapacityMinIODeploymentID = "", ""
	_, err = ResolveCapacityNamespace(ctx, cloud, "knowledge", "aws")
	require.Error(t, err, "dummy ACL cannot be promoted into a cloud account proof")
	client, err := NewKnowledgeClient(cfg)
	require.NoError(t, err)
	_, err = client.ListObjectsV2(ctx, &awss3.ListObjectsV2Input{Bucket: aws.String("knowledge"), Prefix: aws.String("outside/")})
	require.Error(t, err, "capacity policy must not list another prefix")
	uploader := mustNewUploader(t, client, UploaderOptions{Bucket: "knowledge", ArtifactCapabilities: ArtifactStorageCapabilities{Mode: ArtifactStorageModeAWS}})
	store, err := NewKnowledgeStore(uploader)
	require.NoError(t, err)
	data := []byte("isolated capacity proof")
	object := knowledge.Object{Key: "knowledge/capacity-proof/" + knowledge.Digest(data), SHA256: knowledge.Digest(data), ContentType: "text/plain", SizeBytes: int64(len(data)), Data: data}
	require.NoError(t, store.PutImmutable(ctx, object))
	require.Error(t, VerifyEmptyCapacityPrefix(ctx, cfg, "knowledge", "knowledge/", "aws"), "an existing unmetered object cannot be admitted as empty")
	again, err := ResolveCapacityNamespace(ctx, cfg, "knowledge", "aws")
	require.NoError(t, err)
	require.Equal(t, ns, again)
	_, err = client.DeleteObject(ctx, &awss3.DeleteObjectInput{Bucket: aws.String("knowledge"), Key: aws.String(object.Key)})
	require.Error(t, err)
}

func TestEcoservicesMinIOCapacityDeploymentWiring(t *testing.T) {
	ctx, cfg := minIORuntimeFixture(t, true, "ecoservices")
	admin, err := madmin.NewWithOptions(strings.TrimPrefix(cfg.Endpoint, "http://"), &madmin.Options{Creds: credentials.NewStaticV4("ecoservices_local_root", "isolated-minio-root-password", ""), Secure: false})
	require.NoError(t, err)
	info, err := admin.ServerInfo(ctx)
	require.NoError(t, err)
	cfg.CapacityIdentityProvider, cfg.CapacityMinIODeploymentID = MinIOCapacityIdentityProvider, info.DeploymentID
	_, err = ResolveCapacityNamespace(ctx, cfg, "ecoservices", "aws")
	require.NoError(t, err)
	require.NoError(t, VerifyEmptyCapacityPrefix(ctx, cfg, "ecoservices", "ecoservices/files/", "aws"))
	client, err := NewKnowledgeClient(cfg)
	require.NoError(t, err)
	_, err = client.ListObjectsV2(ctx, &awss3.ListObjectsV2Input{Bucket: aws.String("ecoservices"), Prefix: aws.String("outside/")})
	require.Error(t, err)
	_, err = client.DeleteObject(ctx, &awss3.DeleteObjectInput{Bucket: aws.String("ecoservices"), Key: aws.String("ecoservices/files/example")})
	require.Error(t, err)
}
