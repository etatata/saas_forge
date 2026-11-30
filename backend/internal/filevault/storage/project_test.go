package storage

import (
	"testing"
)

func projectConfig(provider string) ProjectConfig {
	c := ProjectConfig{Provider: provider, Bucket: "project-files", Region: "us-west-2", Endpoint: "https://s3.us-west-2.amazonaws.com", Prefix: "new/", AccessKeyID: "test-id", SecretAccessKey: "test-secret"}
	switch provider {
	case "oss":
		c.Region = "cn-beijing"
		c.Endpoint = "https://oss-cn-beijing.aliyuncs.com"
	case "r2":
		c.Region = "auto"
		c.Endpoint = "https://account.r2.cloudflarestorage.com"
	}
	return c
}
func TestEachProjectProviderCanBeConfiguredAlone(t *testing.T) {
	for _, p := range []string{"s3", "r2", "oss"} {
		c := projectConfig(p)
		backend, e := NewProjectStore(c, nil)
		if e != nil || backend.Provider() != p {
			t.Fatalf("%s: %v", p, e)
		}
		c.Region = "wrong"
		if _, e = NewProjectStore(c, nil); e == nil {
			t.Errorf("%s accepted endpoint from another region", p)
		}
	}
}
