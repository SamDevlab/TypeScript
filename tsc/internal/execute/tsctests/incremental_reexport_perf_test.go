package tsctests

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/microsoft/TypeScript/tsc/internal/collections"
	"github.com/microsoft/TypeScript/tsc/internal/execute"
	"github.com/microsoft/TypeScript/tsc/internal/testutil/stringtestutil"
	"github.com/microsoft/TypeScript/tsc/internal/tspath"
)

func TestTscIncrementalReexport100FilePerfAudit(t *testing.T) {
	t.Parallel()
	tsconfig := stringtestutil.Dedent(`{
		"compilerOptions": {
			"module": "nodenext",
			"target": "es2022",
			"incremental": true,
			"declaration": true,
			"outDir": "out"
		}
	}`)
	files := FileMap{
		"/home/src/workspaces/project/tsconfig.json": tsconfig,
		"/home/src/workspaces/project/GE.ts":         "export type GT = { a: number };",
		"/home/src/workspaces/project/HE.ts":         "import { GT } from \"./GE.js\";\nexport { GT };",
		"/home/src/workspaces/project/CR.ts":         "import { GT } from \"./HE.js\";\nexport { GT };",
	}
	for i := 0; i < 95; i++ {
		name := fmt.Sprintf("/home/src/workspaces/project/mod_%02d.ts", i)
		files[name] = fmt.Sprintf("export const val_%02d = %d;", i, i)
	}
	input := &tscInput{
		subScenario:     "perf-100-files",
		files:           files,
		commandLineArgs: []string{"-p", "."},
	}
	ctx := context.Background()
	incSys := newTestSys(input, false)
	execute.CommandLine(ctx, incSys, input.commandLineArgs, incSys)

	incSys.clearOutput()
	incSys.fs.writtenFiles = collections.SyncSet[tspath.RootedFilePath]{}
	incSys.replaceFileText("/home/src/workspaces/project/GE.ts", "export type GT = { a: number };", "export class GT { a = 1; }")

	start := time.Now()
	execute.CommandLine(ctx, incSys, input.commandLineArgs, incSys)
	elapsed := time.Since(start)

	reemitted := len(incSys.fs.writtenFiles.ToSlice())
	for i := 0; i < 95; i++ {
		outJs := tspath.RootedFilePath(fmt.Sprintf("/home/src/workspaces/project/out/mod_%02d.js", i))
		if incSys.fs.writtenFiles.Has(outJs) {
			t.Fatalf("unrelated module %s was unexpectedly re-emitted", outJs)
		}
	}
	if !incSys.fs.writtenFiles.Has("/home/src/workspaces/project/out/CR.js") {
		t.Fatalf("expected CR.js to be re-emitted")
	}
	t.Logf("100-file incremental re-export edit elapsed=%s reemitted_outputs=%d", elapsed, reemitted)
}
