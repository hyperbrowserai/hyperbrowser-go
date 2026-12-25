package hyperbrowser

import (
	"context"
	"iter"
	"time"
)

// VolumesService stores files that sandboxes can mount.
type VolumesService struct{ core *core }

// Volume is stored files.
type Volume struct {
	response
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	Size           *ByteCount `json:"size"`
	TransferAmount *ByteCount `json:"transferAmount"`
}

// VolumeCreateParams names a new volume.
type VolumeCreateParams struct {
	Name string `json:"name"`
}

// Create makes an empty volume.
func (s *VolumesService) Create(ctx context.Context, params VolumeCreateParams) (*Volume, error) {
	return post[Volume](ctx, s.core, pathf("/volume"), params)
}

// Get returns a volume by its ID or name.
func (s *VolumesService) Get(ctx context.Context, idOrName string) (*Volume, error) {
	return get[Volume](ctx, s.core, pathf("/volume/%s", idOrName), nil)
}

// VolumeDeleteResponse is the volume that was removed.
type VolumeDeleteResponse struct {
	response
	Deleted bool   `json:"deleted"`
	ID      string `json:"id"`
	Name    string `json:"name"`
}

// Delete removes a volume, by its ID or name, along with its files.
func (s *VolumesService) Delete(ctx context.Context, idOrName string) (*VolumeDeleteResponse, error) {
	return del[VolumeDeleteResponse](ctx, s.core, pathf("/volume/%s", idOrName), nil)
}

// VolumeListParams filters VolumesService.List.
type VolumeListParams struct {
	Search string `query:"search"`
	// Page starts at 1.
	Page  *int `query:"page"`
	Limit *int `query:"limit"`
}

// VolumeListResponse is one page of volumes.
type VolumeListResponse struct {
	response
	Volumes    []Volume `json:"volumes"`
	TotalCount int      `json:"totalCount"`
	Page       int      `json:"page"`
	PerPage    int      `json:"perPage"`
}

// List returns one page of volumes.
func (s *VolumesService) List(ctx context.Context, params VolumeListParams) (*VolumeListResponse, error) {
	return get[VolumeListResponse](ctx, s.core, pathf("/volume"), params)
}

// All iterates over every volume, fetching pages as needed.
func (s *VolumesService) All(ctx context.Context, params VolumeListParams) iter.Seq2[Volume, error] {
	return eachPage(params.Page, func(page int) ([]Volume, int, int, error) {
		params.Page = &page
		result, err := s.List(ctx, params)
		if err != nil {
			return nil, 0, 0, err
		}
		return result.Volumes, result.TotalCount, result.PerPage, nil
	})
}

// DisksService manages the persistent disks of macOS sandboxes, which are
// available on request.
type DisksService struct{ core *core }

// DiskKind is what a disk is for.
type DiskKind string

const (
	// DiskKindBase is a read-only disk that Hyperbrowser provides.
	DiskKindBase DiskKind = "base"
	// DiskKindWritable is a disk a sandbox can boot and change.
	DiskKindWritable DiskKind = "writable"
	// DiskKindSnapshot is a saved copy of a writable disk.
	DiskKindSnapshot DiskKind = "snapshot"
)

// DiskRuntime is the system a disk holds.
type DiskRuntime string

const (
	DiskRuntimeData    DiskRuntime = "data"
	DiskRuntimeLinux   DiskRuntime = "linux"
	DiskRuntimeWindows DiskRuntime = "windows"
	DiskRuntimeMacOS   DiskRuntime = "macos"
)

// DiskStatus is the state of a disk. A sandbox can boot a ready one.
type DiskStatus string

const (
	DiskStatusCreating     DiskStatus = "creating"
	DiskStatusReady        DiskStatus = "ready"
	DiskStatusAttached     DiskStatus = "attached"
	DiskStatusSnapshotting DiskStatus = "snapshotting"
	DiskStatusDeleting     DiskStatus = "deleting"
	DiskStatusDeleted      DiskStatus = "deleted"
)

// Disk is a persistent disk.
type Disk struct {
	response
	ID           string      `json:"id"`
	Namespace    string      `json:"namespace"`
	Name         string      `json:"name"`
	Runtime      DiskRuntime `json:"runtime"`
	Kind         DiskKind    `json:"kind"`
	SourceDiskID string      `json:"sourceDiskId"`
	SizeMiB      int         `json:"sizeMiB"`
	Status       DiskStatus  `json:"status"`
	// AttachedSessionID is the sandbox using the disk, if any.
	AttachedSessionID string    `json:"attachedSessionId"`
	PendingSnapshotID string    `json:"pendingSnapshotId"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// DiskCreateParams copies a base disk or a snapshot into a writable disk.
type DiskCreateParams struct {
	SourceDiskID string `json:"sourceDiskId"`
	// ID is a UUID of your own, which makes it safe to repeat the request.
	ID     string `json:"id,omitzero"`
	Name   string `json:"name,omitzero"`
	Region Region `json:"region,omitzero"`
	// Namespace can only be "default".
	Namespace string `json:"namespace,omitzero"`
}

// Create makes a writable disk.
func (s *DisksService) Create(ctx context.Context, params DiskCreateParams) (*Disk, error) {
	return post[Disk](ctx, s.core, pathf("/disks"), params)
}

// DiskGetParams are options for DisksService.Get.
type DiskGetParams struct {
	// Region is where to look first.
	Region Region `query:"region"`
}

// Get returns a disk.
func (s *DisksService) Get(ctx context.Context, id string, params DiskGetParams) (*Disk, error) {
	return get[Disk](ctx, s.core, pathf("/disks/%s", id), params)
}

// Delete removes a disk that no sandbox is using.
func (s *DisksService) Delete(ctx context.Context, id string) (*Disk, error) {
	return del[Disk](ctx, s.core, pathf("/disks/%s", id), nil)
}

// DiskSnapshotParams names a disk snapshot.
type DiskSnapshotParams struct {
	// ID is a UUID of your own, which makes it safe to repeat the request.
	ID   string `json:"id,omitzero"`
	Name string `json:"name,omitzero"`
}

// Snapshot saves a copy of a disk that no sandbox is using.
func (s *DisksService) Snapshot(ctx context.Context, id string, params DiskSnapshotParams) (*Disk, error) {
	return post[Disk](ctx, s.core, pathf("/disks/%s/snapshot", id), params)
}

// DiskListParams filters DisksService.List.
type DiskListParams struct {
	// Kind defaults to DiskKindWritable.
	Kind    DiskKind    `query:"kind"`
	Runtime DiskRuntime `query:"runtime"`
	Region  Region      `query:"region"`
	// Offset is how many disks to skip.
	Offset *int `query:"offset"`
	Limit  *int `query:"limit"`
}

// DiskListResponse is some of the disks, and how many there are.
type DiskListResponse struct {
	response
	Disks      []Disk `json:"disks"`
	TotalCount int    `json:"totalCount"`
}

// List returns some of the disks, starting at Offset.
func (s *DisksService) List(ctx context.Context, params DiskListParams) (*DiskListResponse, error) {
	return get[DiskListResponse](ctx, s.core, pathf("/disks"), params)
}

// All iterates over every disk, fetching more as needed.
func (s *DisksService) All(ctx context.Context, params DiskListParams) iter.Seq2[Disk, error] {
	return func(yield func(Disk, error) bool) {
		offset := 0
		if params.Offset != nil {
			offset = *params.Offset
		}
		for {
			params.Offset = &offset
			result, err := s.List(ctx, params)
			if err != nil {
				yield(Disk{}, err)
				return
			}
			for _, disk := range result.Disks {
				if !yield(disk, nil) {
					return
				}
			}
			offset += len(result.Disks)
			if len(result.Disks) == 0 || offset >= result.TotalCount {
				return
			}
		}
	}
}
