package scene

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"regexp"
	"strings"
)

// Layout 使用米制 XZ 平面。图片中心在 (X,Z)，旋转为绕 Y 轴的角度。
type Layout struct {
	Floor *Floor     `json:"floor,omitempty"`
	Plan  *FloorPlan `json:"plan,omitempty"`
	Zones []Zone     `json:"zones,omitempty"`
	Step  float64    `json:"step,omitempty"`
	Snap  bool       `json:"snap,omitempty"`
}
type Floor struct {
	Width float64 `json:"width"`
	Depth float64 `json:"depth"`
	Color string  `json:"color"`
}
type FloorPlan struct {
	Image    string  `json:"image"`
	Width    float64 `json:"width"`
	Depth    float64 `json:"depth"`
	X        float64 `json:"x"`
	Z        float64 `json:"z"`
	Rotation float64 `json:"rotation"`
	Opacity  float64 `json:"opacity"`
	Locked   bool    `json:"locked,omitempty"`
	Hidden   bool    `json:"hidden,omitempty"`
	Publish  bool    `json:"publish,omitempty"`
}
type Zone struct {
	Name   string  `json:"name"`
	Color  string  `json:"color"`
	Height float64 `json:"height"`
	Points []Vec3  `json:"points"`
	Locked bool    `json:"locked,omitempty"`
}

var siteColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (s *Layout) validate() error {
	if s == nil {
		return nil
	}
	if s.Step != 0 && (s.Step < 0.001 || s.Step > 100) {
		return fmt.Errorf("吸附步长应在 0.001 到 100 米之间")
	}
	if f := s.Floor; f != nil && (f.Width <= 0 || f.Depth <= 0 || !siteColor.MatchString(f.Color)) {
		return fmt.Errorf("地面尺寸或颜色无效")
	}
	if p := s.Plan; p != nil {
		if p.Width <= 0 || p.Depth <= 0 || p.Opacity < 0 || p.Opacity > 1 {
			return fmt.Errorf("底图尺寸或透明度无效")
		}
		prefix, encoded, _ := strings.Cut(p.Image, ",")
		const limit = 8 << 20
		if (prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64") || len(encoded) > base64.StdEncoding.EncodedLen(limit) {
			return fmt.Errorf("底图须为不超过 8 MiB 的内嵌 PNG 或 JPEG")
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(data) > limit {
			return fmt.Errorf("底图编码或大小无效")
		}
		cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || prefix != "data:image/"+kind+";base64" || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 32<<20 {
			return fmt.Errorf("底图格式或分辨率无效")
		}
	}
	for i, z := range s.Zones {
		if strings.TrimSpace(z.Name) == "" || z.Height < 0 || !siteColor.MatchString(z.Color) || !validPolygon(z.Points) {
			return fmt.Errorf("分区 %d 的名称、颜色、高度或轮廓无效", i+1)
		}
	}
	return nil
}

func turn(a, b, c Vec3) float64 { return (b[0]-a[0])*(c[2]-a[2]) - (b[2]-a[2])*(c[0]-a[0]) }

func intersect(a, b, c, d Vec3) bool {
	for _, k := range []int{0, 2} {
		if max(a[k], b[k]) < min(c[k], d[k]) || max(c[k], d[k]) < min(a[k], b[k]) {
			return false
		}
	}
	return turn(a, b, c)*turn(a, b, d) <= 0 && turn(c, d, a)*turn(c, d, b) <= 0
}

func validPolygon(p []Vec3) bool {
	n := len(p)
	if n < 3 || n > 256 {
		return false
	}
	area := 0.0
	for i, a := range p {
		b := p[(i+1)%n]
		if a[1] != 0 || a == b {
			return false
		}
		area += a[0]*b[2] - b[0]*a[2]
		for j := i + 2; j < n; j++ {
			if i == 0 && j == n-1 {
				continue
			}
			if intersect(a, b, p[j], p[(j+1)%n]) {
				return false
			}
		}
	}
	return math.Abs(area) > 1e-9
}
