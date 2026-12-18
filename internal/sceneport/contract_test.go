package sceneport

import (
	"strings"
	"testing"
)

func TestPackageSceneContract(t *testing.T) {
	for _, tc := range []struct{ data, issue string }{
		{`{"version":"7.0","twins":[]}`, "7.0"},
		{`{"version":"1.0","twins":[]}`, "1.0"},
		{`{"twins":[]}`, "version"},
		{`{"version":"1.1","revision":1,"unit":"m","twins":[{"id":"p"},{"id":"p"}]}`, "重复"},
		{`{"version":"1.1","revision":1,"unit":"m","twins":[{"id":"pump","component":"model","type":"pump","assetId":"missing","transform":{"p":[0,0,0],"r":[0,0,0],"s":[1,1,1]}}]}`, "missing"},
	} {
		if _, _, err := publishedScene([]byte(tc.data), 1); err == nil || !strings.Contains(err.Error(), tc.issue) {
			t.Errorf("场景包应指出 %s，得到 %v", tc.issue, err)
		}
	}
}
