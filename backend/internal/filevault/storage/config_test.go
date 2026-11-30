package storage

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureConfig = `{
 "default_backend_id":"oss-dev",
 "replication":{"oss_backend_id":"oss-dev","r2_backend_id":"r2-dev","system_source_backend_ids":[]},
 "backends":[
  {"id":"oss-dev","provider":"aliyun_oss","bucket":"test-bucket","region":"cn-beijing","endpoint":"https://oss-cn-beijing.aliyuncs.com","use_cname":false,"oss_write_mode":"local_test","credentials":{"access_key_id_env":"ali_AccessKeyId","access_key_secret_env":"ali_AccessKeySecret"}},
  {"id":"r2-dev","provider":"cloudflare_r2","bucket":"test-private","region":"auto","endpoint":"https://test.r2.cloudflarestorage.com","use_cname":false,"credentials":{"access_key_id_env":"R2_ACCESS_KEY_ID","access_key_secret_env":"R2_SECRET_ACCESS_KEY"}}
 ]}`

func TestConfigurationLoadsEnvironmentReferencesAndRejectsAmbiguousSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := os.WriteFile(path, []byte(fixtureConfig), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	backend, err := cfg.Backend(cfg.Replication.OSSID)
	if err != nil || backend.Credentials.IDEnv != "ali_AccessKeyId" || backend.OSSWriteMode != "local_test" {
		t.Fatal("existing OSS config references were not preserved")
	}
	for _, input := range []string{
		strings.Replace(fixtureConfig, `"oss_backend_id":"oss-dev"`, `"oss_backend_id":"r2-dev"`, 1),
		strings.Replace(fixtureConfig, `"default_backend_id":"oss-dev"`, `"default_backend_id":"missing"`, 1),
		strings.Replace(fixtureConfig, `"r2_backend_id":"r2-dev"`, `"r2_backend_id":"missing"`, 1),
		strings.Replace(fixtureConfig, `"id":"r2-dev"`, `"id":"oss-dev"`, 1),
		fixtureConfig + `{"unexpected":true}`,
		strings.Replace(fixtureConfig, `"use_cname":false`, `"use_cname":true`, 1),
	} {
		if err = os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = LoadFile(path); err == nil {
			t.Fatal("ambiguous or unsafe configuration accepted")
		}
	}
}

func TestSingleS3ConfigLoadsWithoutReplicaPair(t *testing.T) {
	const single = `{"default_backend_id":"one","backends":[{"id":"one","provider":"aws_s3","bucket":"project-files","region":"eu-west-1","endpoint":"https://s3.eu-west-1.amazonaws.com","credentials":{"access_key_id_env":"ID","access_key_secret_env":"KEY"}}]}`
	path := filepath.Join(t.TempDir(), "storage.json")
	if err := os.WriteFile(path, []byte(single), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err != nil {
		t.Fatal(err)
	}
}
