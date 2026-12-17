package tsctests

import (
	"context"
	"strings"
	"testing"

	"github.com/microsoft/TypeScript/tsc/internal/collections"
	"github.com/microsoft/TypeScript/tsc/internal/core"
	"github.com/microsoft/TypeScript/tsc/internal/execute"
	"github.com/microsoft/TypeScript/tsc/internal/testutil/stringtestutil"
	"github.com/microsoft/TypeScript/tsc/internal/tspath"
)

func TestTscIncrementalReexportTypeValueChange(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name               string
		isolatedModules    bool
		declaration        bool
		transitiveFourHop  bool
		withNonAffected    bool
		initialGE          string
		editedGE           string
	}{
		{
			name:      "type-to-class",
			initialGE: "export type GT = { a: number };",
			editedGE:  "export class GT { a = 1; }",
		},
		{
			name:      "class-to-type",
			initialGE: "export class GT { a = 1; }",
			editedGE:  "export type GT = { a: number };",
		},
		{
			name:            "isolated-type-to-class",
			isolatedModules: true,
			initialGE:       "export type GT = { a: number };",
			editedGE:        "export class GT { a = 1; }",
		},
		{
			name:            "isolated-class-to-type",
			isolatedModules: true,
			initialGE:       "export class GT { a = 1; }",
			editedGE:        "export type GT = { a: number };",
		},
		{
			name:        "declaration-true",
			declaration: true,
			initialGE:   "export type GT = { a: number };",
			editedGE:    "export class GT { a = 1; }",
		},
		{
			name:              "transitive-3-hop",
			transitiveFourHop: true,
			initialGE:         "export type GT = { a: number };",
			editedGE:          "export class GT { a = 1; }",
		},
		{
			name:            "no-overinvalidation",
			withNonAffected: true,
			initialGE:       "export type GT = { a: number };",
			editedGE:        "export class GT { a = 1; }",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			extraOpts := ""
			if tc.isolatedModules {
				extraOpts += `"isolatedModules": true,` + "\n\t\t\t\t\t"
			}
			if tc.declaration {
				extraOpts += `"declaration": true,` + "\n\t\t\t\t\t"
			}
			tsconfig := stringtestutil.Dedent(`{
				"compilerOptions": {
					"module": "nodenext",
					"target": "es2022",
					"incremental": true,
					` + extraOpts + `"outDir": "out"
				}
			}`)
			files := FileMap{
				"/home/src/workspaces/project/tsconfig.json": tsconfig,
				"/home/src/workspaces/project/GE.ts":         tc.initialGE,
				"/home/src/workspaces/project/HE.ts":         "import { GT } from \"./GE.js\";\nexport { GT };",
				"/home/src/workspaces/project/CR.ts":         "import { GT } from \"./HE.js\";\nexport { GT };",
			}
			if tc.transitiveFourHop {
				files["/home/src/workspaces/project/MID.ts"] = "import { GT } from \"./HE.js\";\nexport { GT };"
				files["/home/src/workspaces/project/CR.ts"] = "import { GT } from \"./MID.js\";\nexport { GT };"
			}
			if tc.withNonAffected {
				files["/home/src/workspaces/project/UNRELATED.ts"] = "export const untouched = 42;"
				files["/home/src/workspaces/project/UNRELATED_DEP.ts"] = "export { untouched } from \"./UNRELATED.js\";"
				files["/home/src/workspaces/project/TYPEONLY.ts"] = "export type { GT } from \"./HE.js\";"
			}
			input := &tscInput{
				subScenario:     tc.name,
				files:           files,
				commandLineArgs: []string{"-p", "."},
			}
			ctx := context.Background()
			incSys := newTestSys(input, false)
			execute.CommandLine(ctx, incSys, input.commandLineArgs, incSys)
			incSys.clearOutput()
			incSys.fs.writtenFiles = collections.SyncSet[tspath.RootedFilePath]{}
			incSys.replaceFileText("/home/src/workspaces/project/GE.ts", tc.initialGE, tc.editedGE)
			execute.CommandLine(ctx, incSys, input.commandLineArgs, incSys)

			cleanSys := newTestSys(input, true)
			cleanSys.replaceFileText("/home/src/workspaces/project/GE.ts", tc.initialGE, tc.editedGE)
			execute.CommandLine(ctx, cleanSys, input.commandLineArgs, cleanSys)

			diff := getDiffForIncremental(incSys, cleanSys)
			if diff != "" {
				t.Fatalf("incremental vs clean diff for %s:\n%s", tc.name, diff)
			}
			crText, ok := incSys.fsFromFileMap().ReadFile("/home/src/workspaces/project/out/CR.js")
			if !ok {
				t.Fatalf("expected out/CR.js to exist")
			}
			hasGT := strings.Contains(crText, "exports.GT") || strings.Contains(crText, "Object.defineProperty(exports, \"GT\"")
			wantGT := core.IfElse(strings.Contains(tc.editedGE, "class GT"), true, false)
			if hasGT != wantGT {
				t.Fatalf("CR.js GT export mismatch: got %v want %v\n%s", hasGT, wantGT, crText)
			}
			if tc.declaration {
				crDts, ok := incSys.fsFromFileMap().ReadFile("/home/src/workspaces/project/out/CR.d.ts")
				if !ok {
					t.Fatalf("expected out/CR.d.ts to exist")
				}
				if !strings.Contains(crDts, "GT") {
					t.Fatalf("expected CR.d.ts to re-export GT:\n%s", crDts)
				}
			}
			if tc.withNonAffected {
				if incSys.fs.writtenFiles.Has("/home/src/workspaces/project/out/UNRELATED.js") {
					t.Fatalf("UNRELATED.js should not be re-emitted on incremental GE.ts edit")
				}
				if incSys.fs.writtenFiles.Has("/home/src/workspaces/project/out/UNRELATED_DEP.js") {
					t.Fatalf("UNRELATED_DEP.js should not be re-emitted on incremental GE.ts edit")
				}
				if !incSys.fs.writtenFiles.Has("/home/src/workspaces/project/out/CR.js") {
					t.Fatalf("expected CR.js to be re-emitted on incremental GE.ts edit")
				}
			}
		})
	}
}
