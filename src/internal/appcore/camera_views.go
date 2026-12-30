package appcore

import (
	"fmt"
	"strings"
)

// CameraViewByID は指定したIDの構図を返す。
func CameraViewByID(views []CameraViewConfig, viewID string) (CameraViewConfig, bool) {
	viewID = strings.TrimSpace(viewID)
	for _, view := range views {
		if view.ID == viewID {
			return view, true
		}
	}
	return CameraViewConfig{}, false
}

// ApplyShot はいまのカメラの位置と設定を構図へ写す。受信していない設定は元の値を残す。
func (v *CameraViewConfig) ApplyShot(pose CameraPoseConfig, zoom *float64, exposure *float64) {
	v.Pose = pose
	if zoom != nil {
		v.Zoom = zoom
	}
	if exposure != nil {
		v.Exposure = exposure
	}
	v.Calibrated = true
}

// NewCameraViewFrom は元の構図の設定を写した、一覧の最後に並ぶ新しい構図を返す。
func NewCameraViewFrom(views []CameraViewConfig, source CameraViewConfig) CameraViewConfig {
	return CameraViewConfig{
		ID:              newCameraViewID(views),
		Name:            fmt.Sprintf("構図 %d", len(views)+1),
		Enabled:         source.Enabled,
		SortOrder:       nextCameraViewSortOrder(views),
		CoordinateSpace: source.CoordinateSpace,
		Pose:            source.Pose,
		Zoom:            copyPointer(source.Zoom),
		Exposure:        copyPointer(source.Exposure),
		FocalDistance:   copyPointer(source.FocalDistance),
		Aperture:        copyPointer(source.Aperture),
		LookAtMe:        copyPointer(source.LookAtMe),
		ShowUIInCamera:  copyPointer(source.ShowUIInCamera),
		LocalPlayer:     copyPointer(source.LocalPlayer),
		RemotePlayer:    copyPointer(source.RemotePlayer),
		Environment:     copyPointer(source.Environment),
		SettleDelayMS:   source.SettleDelayMS,
		CaptureDelayMS:  source.CaptureDelayMS,
		Calibrated:      source.Calibrated,
	}
}

func copyPointer[T any](value *T) *T {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func newCameraViewID(views []CameraViewConfig) string {
	for i := len(views) + 1; ; i++ {
		id := fmt.Sprintf("view-%d", i)
		if _, exists := CameraViewByID(views, id); !exists {
			return id
		}
	}
}

func nextCameraViewSortOrder(views []CameraViewConfig) int {
	maxOrder := 0
	for _, view := range views {
		maxOrder = max(maxOrder, view.SortOrder)
	}
	return maxOrder + 10
}
