# Build ListingKit images without inheriting old releases

Run from a checkout containing the build entry below. Select an explicit local Git
commit/ref and a fresh receipt directory:

```powershell
pwsh -NoProfile -File scripts/release/build-listingkit-images.ps1 `
  -SourceRef <approved-commit> -Component All -OutputDirectory <receipt-directory>
```

`Backend` or `UI` can be selected independently. The command builds local
`local/current-application:git-<full-commit>` and
`local/listingkit-ui:git-<full-commit>` images for linux/amd64. It never starts
containers, reads runtime manifests, pushes images, applies Compose, initializes
schemas, prunes caches or deletes data. Existing release/deploy retirement gates
remain in force. Build success is not rollout or product acceptance.

The source context is a Git archive of the selected commit, including that
commit's standard Dockerfiles. Dirty files, untracked private manifests,
node_modules and local build directories are excluded unless tracked in Git.
Changes to Dockerfiles must therefore be committed before selecting them. The
receipt records commit, tree, image IDs, sizes and layer counts; it is written
only after all selected images build and pass the application-layer checks.
Existing receipts are never silently reused or overwritten. A failed validation
may leave an image tag for diagnosis, but produces no success receipt.

## Runtime construction

The canonical backend target is `data-services-runtime` in
`deployments/docker/Dockerfile.account-compose`. Its browser base contains Ubuntu,
system libraries and the driver/Chromium matching go.mod's Playwright SDK.
The installer is compiled separately from application source, so application-only
changes reuse the browser dependency layers. The serving target copies one
stripped current-application binary to `/usr/local/bin/current-application`.
Schema/acceptance executables are built only by their separate targets.

For an explicitly approved historical commit whose standard Dockerfile has the
`runtime` serving target, select it with `-BackendTarget runtime`. For example:

```powershell
pwsh -NoProfile -File scripts/release/build-listingkit-images.ps1 `
  -SourceRef 8478800e31bf2e126bd03fae5ec45536056d823e -Component All `
  -BackendTarget runtime -OutputDirectory <fresh-receipt-directory>
```

The default remains `data-services-runtime`; a missing selected target fails the
build without auto-detection or fallback. A non-default backend target adds
`-runtime` to the backend image tag and receipt filename, keeping it separate
from the default target's artifacts. The backend image label
`io.shuomi.build.backend-target` and receipt image entry's `target` record the
selection. UI tags and builds are unchanged. This option only builds the selected
commit's serving image; it does not authorize deployment or adapt application,
database, authentication or session contracts.

The UI uses the existing `Dockerfile.listingkit-ui`: a clean Node runtime and
only Next standalone/static/public output. Both paths reuse Docker's dependency
cache; compiler, module and package caches stay outside serving image layers.
The receipt identifies the actual images; upstream base tags can change, so it
does not claim bit-for-bit reproducibility across base-image updates.

Do not create release Dockerfiles with `FROM local/current-application:<old>` or
`FROM local/listingkit-ui:<old>`. Do not COPY the backend to two executable paths.
Removing old files in a later RUN does not remove the bytes from lower layers.
Build history checks reject repeated application COPY layers. The one-time
scratch/merged-filesystem rebuild used for disk recovery is not this source build
entry and must not become a chain of patch images.

## Retained instances

After separately authorized rollout, update only the intended service image in
the final retained image overlay. Preserve project/environment, private mounts,
network namespace, commands and named volumes. Never run `down -v`, old
initializers or generic prune as part of image building. Keep build and deploy
as separate operations; this change does not reopen production release.

For an existing local instance that already uses guarded Docker recovery, see
[retained startup and pair cutover](../../deployments/docker/retained/README.md).
Keep the instance adapter, credentials, backup, and approved release record local.

## 开发与试用：避免重复和无效工作

复用现有实例、配置、镜像及与待验证代码/范围相符的证据，只核实际变化和风险；不机械新建环境、重建、部署、重复验收或冒称旧 PASS 是新执行。现行硬门槛有冲突时识别并处理，不绕过安全、权限或数据约束。

- 隔离演练、备份/恢复限于实际风险资源；普通 UI、重启、换镜像不默认全量备份及跨 owner 恢复。不可逆数据、schema 或权限变更须评估后果及可恢复性，保全用户数据。
- 更新保留实例前核实际配置，保持原可用功能、数据、身份、权限；冲突采用最小调整，不为单项验收关闭其他功能。
- 临时资源先查复用、记录用途/归属；确认不再使用且清理获授权后按范围处理，禁止通用 prune 或删除不明资源/卷。

## Match a retained image to a receipt

Source preparation does not inspect retained containers or private Compose files.
A later, separately authorized deployment owner must compare only the required
non-secret image metadata with a trusted receipt; do not dump environment values,
mount contents, runtime manifests or credentials.

1. Resolve the approved `sourceCommit` and its Git tree; both must exactly match
   `sourceCommit` / `sourceTree` in the receipt. Confirm the selected serving target
   contains the required application modules. An older backend without kernel
   HTTP/runtime/schema code cannot gain that capability from an ingress route.
2. Select the receipt's correct component/target. Compare its full
   `images[].imageId` (`sha256:` plus 64 lowercase hex digits) to the container's
   immutable image ID (`.Image`), then inspect that exact image ID for revision,
   tree and backend-target labels. Do not compare only the mutable image tag,
   container labels or a short ID. A registry RepoDigest identifies a different
   object and must not be substituted for the local image ID.
3. A missing receipt, ID mismatch, conflicting labels or a tree/target mismatch
   leaves source provenance **UNPROVEN**. Stop the proposed rollout; do not infer
   which label is correct or repair labels to make the evidence agree. Labels
   alone never prove which source produced a binary. Reuse the existing builder
   with an approved fixed commit and fresh receipt directory to prepare a new
   provable candidate, subject to separate build authorization.

The builder rejects malformed/missing inspected image IDs and mismatched source
or target labels before writing a success receipt. Its history checks use the
inspected immutable ID. A successful receipt records build provenance; it is not
proof of the retained instance's schema, identity, module configuration or actual
kernel releases. Those gates and the separately authorized rollback responsibilities
are listed in [the kernel handoff](browser-kernel-catalog.md#逐项切换与回退清单).
