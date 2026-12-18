package scene

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestLayoutContract(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 2))); err != nil {
		t.Fatal(err)
	}
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	input := fmt.Sprintf(`{"version":"1.1","unit":"m","project":"site","revision":2,"twins":[],"layout":{"step":0.1,"floor":{"width":16,"depth":8,"color":"#112233"},"plan":{"image":%q,"x":2,"z":-1,"rotation":30,"width":10,"depth":5,"opacity":0.6,"locked":true},"zones":[{"name":"西区","points":[[0,0,0],[3,0,0],[1,0,2]],"color":"#24618b","height":0.2}]}}`, data)
	if _, err := Parse([]byte(input)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]string{
		{data, "https://invalid/plan.jpg"}, {data, "data:image/png;base64,QQ=="}, {"\"width\":10", "\"width\":0"}, {"0.6", "1.1"},
		{"#24618b", "blue"}, {"[1,0,2]", "[4,0,0]"}, {"[1,0,2]", "[1,1,2]"}, {"[1,0,2]", "[1,0,2],[2,0,-2]"},
	} {
		if _, err := Parse([]byte(strings.Replace(input, bad[0], bad[1], 1))); err == nil {
			t.Errorf("接受了错误的底图或区域 %s", bad[1])
		}
	}
}
