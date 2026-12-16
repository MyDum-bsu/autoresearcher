// Command offline provisions a disposable trust root for the three fixed
// verifier controls in engine/v6/tests/test_v6_pipeline.py. No input path or
// candidate bytes can be added to this pinned set by the test process.
package main

import (
	"autoresearcher/internal/novelty"
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
)

func public() []byte {
	p, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		panic(err)
	}
	return p
}
func write(name string, v any) []byte {
	b, err := novelty.Canonical(v)
	if err != nil {
		panic(err)
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0400)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if _, err = f.Write(b); err != nil {
		panic(err)
	}
	return b
}
func main() {
	dir := os.Args[1]
	cfg := novelty.Config{PolicyPath: filepath.Join(dir, "policy.json"), Domain: "general-math", ReplayArchive: true, ArchiveManifest: filepath.Join(dir, "archive.json")}
	raw := write(cfg.ArchiveManifest, novelty.ArchiveManifest{SchemaVersion: 3, Entries: []novelty.ArchiveEntry{
		{ChallengeSHA256: "b138ce0a7f46fbc93ca1575d81074cdd0a2a4e9fb58e48f1b7cbe9a118a5fcff", TargetDecl: "v6_pos_target"},  // pos_mathlib_dag
		{ChallengeSHA256: "c13cc7e08e6cf1ff90b09350f954180a1fe6a58c2daab56f941db1bb8a3c7af5", TargetDecl: "Solution.other"}, // TargetProp
		{ChallengeSHA256: "14b176f4a9dfaea89cd3f41db61c651864c703a3e526821986d9f6379dee2528", TargetDecl: "ok_t"},           // ok_t
	}})
	write(cfg.PolicyPath, novelty.Policy{SchemaVersion: 2, OwnerPub: public(), SweepPub: public(), RedTeamPubs: map[string][]byte{"google": public(), "openai": public(), "anthropic": public()}, Skew: 300, MaxTTLHours: 1, ArchiveManifestSHA256: fmt.Sprintf("%x", sha256.Sum256(raw))})
	b, err := novelty.Canonical(cfg.VerifyArgs("track0", "offline-controls"))
	if err != nil {
		panic(err)
	}
	fmt.Println(string(b))
}
