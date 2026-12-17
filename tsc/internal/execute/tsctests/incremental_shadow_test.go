package tsctests

import (
	"context"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/internal/collections"
	"github.com/microsoft/TypeScript/tsc/internal/execute"
	"github.com/microsoft/TypeScript/tsc/internal/execute/tsc"
	"github.com/microsoft/TypeScript/tsc/internal/testutil/stringtestutil"
	"github.com/microsoft/TypeScript/tsc/internal/tspath"
)

func TestTscIncrementalShadowFileRemoved(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name            string
		editMid         bool
		declarationEmit bool
	}{
		{name: "shadow-removed", editMid: false, declarationEmit: false},
		{name: "shadow-removed-with-mid-edit", editMid: true, declarationEmit: false},
		{name: "shadow-removed-declaration-emit", editMid: false, declarationEmit: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tsconfig := stringtestutil.Dedent(`{
				"compilerOptions": {
					"module": "preserve",
					"target": "es2022",
					"incremental": true,
					"noEmit": true,
					"types": [],
					"skipLibCheck": true
				}
			}`)
			if tc.declarationEmit {
				tsconfig = stringtestutil.Dedent(`{
					"compilerOptions": {
						"module": "preserve",
						"target": "es2022",
						"incremental": true,
						"declaration": true,
						"outDir": "out",
						"types": [],
						"skipLibCheck": true
					}
				}`)
			}
			cleanArgs := []string{"--incremental", "--pretty", "false"}
			if !tc.declarationEmit {
				cleanArgs = []string{"--noEmit", "--incremental", "--pretty", "false"}
			}
			input := &tscInput{
				subScenario: tc.name,
				files: FileMap{
					"/home/src/workspaces/project/tsconfig.json": tsconfig,
					"/home/src/workspaces/project/a/index.ts":    `export const n = "x";`,
					"/home/src/workspaces/project/mid.ts":        `export { n } from "./a";`,
					"/home/src/workspaces/project/main.ts":       `import { n } from "./mid"; export const x: number = n;`,
					"/home/src/workspaces/project/unrelated.ts":  `export const ok: number = 1;`,
				},
				commandLineArgs: cleanArgs,
			}
			ctx := context.Background()
			incSys := newTestSys(input, false)
			// 1. Initial build: TS2322
			res1 := execute.CommandLine(ctx, incSys, input.commandLineArgs, incSys)
			if res1.Status == tsc.ExitStatusSuccess {
				t.Fatalf("expected step 1 to fail with TS2322, got status 0")
			}

			// 2. Add shadowing a.ts exporting number -> clean
			incSys.clearOutput()
			incSys.writeFileNoError("/home/src/workspaces/project/a.ts", "export const n = 1;")
			res2 := execute.CommandLine(ctx, incSys, input.commandLineArgs, incSys)
			if res2.Status != tsc.ExitStatusSuccess {
				t.Fatalf("expected step 2 to succeed, got status %v:\n%s", res2.Status, incSys.getOutput(true))
			}

			// 3. Remove shadowing a.ts -> must report TS2322 again
			incSys.clearOutput()
			incSys.fs.writtenFiles = collections.SyncSet[tspath.RootedFilePath]{}
			incSys.removeNoError("/home/src/workspaces/project/a.ts")
			if tc.editMid {
				incSys.replaceFileText("/home/src/workspaces/project/mid.ts", "export { n }", "// touched\nexport { n }")
			}
			res3 := execute.CommandLine(ctx, incSys, input.commandLineArgs, incSys)
			out3 := incSys.getOutput(true)
			if res3.Status == tsc.ExitStatusSuccess || !strings.Contains(out3, "error TS2322") {
				t.Fatalf("expected incremental step 3 to report TS2322, status=%v out:\n%s", res3.Status, out3)
			}
			if tc.declarationEmit {
				if incSys.fs.writtenFiles.Has("/home/src/workspaces/project/out/unrelated.d.ts") || incSys.fs.writtenFiles.Has("/home/src/workspaces/project/out/unrelated.js") {
					t.Fatalf("unrelated outputs were unexpectedly re-emitted: %v", incSys.fs.writtenFiles.ToSlice())
				}
			}

			// 4. Compare against fresh build on identical post-removal tree
			cleanInput := &tscInput{
				subScenario: tc.name + "-clean",
				files: FileMap{
					"/home/src/workspaces/project/tsconfig.json": tsconfig,
					"/home/src/workspaces/project/a/index.ts":    `export const n = "x";`,
					"/home/src/workspaces/project/mid.ts":        incSys.readFileNoError("/home/src/workspaces/project/mid.ts"),
					"/home/src/workspaces/project/main.ts":       `import { n } from "./mid"; export const x: number = n;`,
					"/home/src/workspaces/project/unrelated.ts":  `export const ok: number = 1;`,
				},
				commandLineArgs: cleanArgs,
			}
			cleanSys := newTestSys(cleanInput, true)
			resClean := execute.CommandLine(ctx, cleanSys, cleanInput.commandLineArgs, cleanSys)
			if res3.Status != resClean.Status {
				t.Fatalf("incremental vs clean exit status mismatch: inc=%v clean=%v", res3.Status, resClean.Status)
			}
			if diff := getDiffForIncremental(incSys, cleanSys); diff != "" {
				t.Fatalf("incremental vs clean diff:\n%s", diff)
			}
		})
	}
}
