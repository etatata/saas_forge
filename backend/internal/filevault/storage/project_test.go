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

func TestProjectUsesOneBucketAndLogicalKeyForAllWorkspaces(t *testing.T) {
	for _, p := range []string{"s3", "r2", "oss"} {
		c := projectConfig(p)
		b, e := NewProjectStore(c, nil)
		if e != nil {
			t.Fatal(e)
		}
		for _, key := range []string{"workspaces/alpha/images/image-1", "workspaces/beta/videos/clip-2.mp4", "workspaces/beta/attachments/报告 1.pdf"} {
			loc, e := b.Location(key)
			if e != nil || loc.Key != "new/"+key || loc.Provider != p || loc.Bucket != c.Bucket {
				t.Errorf("%s/%s location=%v err=%v", p, key, loc, e)
			}
		}
		for _, key := range []string{"", "../old/key", "/old/key", "one//two", "a/../other", "a%2Fkey"} {
			if _, e = b.Location(key); e == nil {
				t.Errorf("invalid key %q", key)
			}
		}
	}
	c := Backend{ID: "s3", Provider: "aws_s3", Bucket: "project-files", Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com"}
	c.Credentials.IDEnv, c.Credentials.SecretEnv = "ID", "SECRET"
	b, e := NewRemote(c, func(string) string { return "test" }, "backup/", nil)
	if e != nil {
		t.Fatal(e)
	}
	loc, e := b.Location("00000000-0000-0000-0000-000000000001")
	if e != nil || loc.Provider != "s3" {
		t.Error("AWS SDK remote mislabeled cloud location", loc.Provider)
	}
}
