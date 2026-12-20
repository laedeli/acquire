package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Whoever writes the sentence writes the code, in the same statement: every
// string literal of this package that sets detail sets detail_code, detail_data
// and detail_proof in the same literal. Read from the source, so a writer that
// stops writing them fails here without a database.
var (
	sqlComment = regexp.MustCompile(`--[^\n]*`)
	// detail as a column that is set: not a qualified one (a.detail), not a
	// longer name (detail_code, search_detail); with or without space round "="
	setsDetail    = regexp.MustCompile(`(?:^|[^\w.])detail\s*=`)
	setsDetailTup = regexp.MustCompile(`\(\s*(?:[^()]*[^\w.])?detail\s*(?:,[^()]*)?\)\s*=`)
	setsCode      = regexp.MustCompile(`(?:^|[^\w.])detail_code\s*=`)
	setsData      = regexp.MustCompile(`(?:^|[^\w.])detail_data\s*=`)
	setsProof     = regexp.MustCompile(`(?:^|[^\w.])detail_proof\s*=`)
)

// detailPieces are the literals that set detail and cannot set the rest: a
// piece joined into a statement elsewhere. Each stands as a part of the
// literal, with the reason; the test fails on an entry it no longer finds.
var detailPieces = map[string]string{}

// statementHead is the table an UPDATE or an INSERT names.
var statementHead = regexp.MustCompile(`(?i)\b(?:UPDATE|INSERT\s+INTO)\s+(?:ONLY\s+)?(\w+)`)

// ofAnotherTable is whether a literal is a statement of another table that has
// a detail column of its own (target_grabs, imports, ...): it names its
// statements' tables and none is the targets'. A literal that names no table
// (a piece) is not one.
func ofAnotherTable(sql string) bool {
	heads := statementHead.FindAllStringSubmatch(withoutSQLComments(sql), -1)
	for _, h := range heads {
		if h[1] == "acquisition_targets" {
			return false
		}
	}
	return len(heads) > 0
}

// withoutSQLComments is the statement as the database reads it: a comment
// (from "--" to the end of its line) is no part of it.
func withoutSQLComments(sql string) string { return sqlComment.ReplaceAllString(sql, "") }

// setsTargetDetail is whether a statement sets detail.
func setsTargetDetail(sql string) bool {
	sql = withoutSQLComments(sql)
	return setsDetail.MatchString(sql) || setsDetailTup.MatchString(sql)
}

// detailPairMissing are the columns of the pair a statement that sets detail
// does not set.
func detailPairMissing(sql string) []string {
	sql = withoutSQLComments(sql)
	var out []string
	for name, re := range map[string]*regexp.Regexp{"detail_code": setsCode, "detail_data": setsData, "detail_proof": setsProof} {
		if !re.MatchString(sql) {
			out = append(out, name)
		}
	}
	return out
}

type sqlLiteral struct{ where, sql string }

// detailWriterProblems checks every literal that sets detail, whatever else it
// names, and returns what is wrong and how many it checked.
func detailWriterProblems(lits []sqlLiteral, pieces map[string]string) (problems []string, seen int) {
	found := map[string]bool{}
	for _, l := range lits {
		if !setsTargetDetail(l.sql) || ofAnotherTable(l.sql) {
			continue
		}
		seen++
		exempt := false
		for part := range pieces {
			if strings.Contains(l.sql, part) {
				found[part] = true
				exempt = true
			}
		}
		if exempt {
			continue
		}
		if missing := detailPairMissing(l.sql); len(missing) > 0 {
			problems = append(problems, l.where+": a literal sets detail and not "+strings.Join(missing, ", ")+":\n"+l.sql)
		}
	}
	for part, reason := range pieces {
		if !found[part] {
			problems = append(problems, "the list of pieces holds "+strconv.Quote(part)+" ("+reason+"), which no literal holds now")
		}
	}
	return problems, seen
}

// literalsOf are the string literals of a Go file.
func literalsOf(t *testing.T, fset *token.FileSet, f *ast.File) []sqlLiteral {
	var out []sqlLiteral
	ast.Inspect(f, func(node ast.Node) bool {
		if lit, ok := node.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if sql, err := strconv.Unquote(lit.Value); err == nil {
				out = append(out, sqlLiteral{fset.Position(lit.Pos()).String(), sql})
			}
		}
		return true
	})
	return out
}

func TestEveryWriterOfATargetsDetailWritesItsCode(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var lits []sqlLiteral
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			if !strings.HasSuffix(name, "_test.go") {
				lits = append(lits, literalsOf(t, fset, f)...)
			}
		}
	}
	problems, seen := detailWriterProblems(lits, detailPieces)
	for _, p := range problems {
		t.Error(p)
	}
	if seen < 15 {
		t.Errorf("only %d literals that set detail were found: the scan reads nothing", seen)
	}
}

// No other package writes a target's detail: a literal of one that names the
// table and sets detail fails here.
func TestNoOtherPackageSetsATargetsDetail(t *testing.T) {
	fset := token.NewFileSet()
	files := 0
	for _, root := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if filepath.Clean(path) == filepath.Clean("../../internal/store") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			files++
			for _, l := range literalsOf(t, fset, f) {
				if namesTargetsAndSetsDetail(l.sql) {
					t.Errorf("%s: a literal outside the store package sets a target's detail:\n%s", l.where, l.sql)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 20 {
		t.Errorf("only %d files were read: the scan reads nothing", files)
	}
}

func namesTargetsAndSetsDetail(sql string) bool {
	return strings.Contains(withoutSQLComments(sql), "acquisition_targets") && setsTargetDetail(sql)
}

// The checking functions object to a statement of each form the scan has to
// see: made-up statements that escape a looser reading.
func TestTheScanOfTheWritersObjectsToTheFormsThatEscapeIt(t *testing.T) {
	const pair = ", detail_code = $3, detail_data = $4, detail_proof = $5"
	// 1. no space round "=", and the longer names are not taken for detail
	for _, sql := range []string{
		"UPDATE acquisition_targets SET detail=$2 WHERE id = $1",
		"UPDATE acquisition_targets SET detail =$2 WHERE id = $1",
		"UPDATE acquisition_targets SET detail= $2 WHERE id = $1",
		"UPDATE acquisition_targets SET detail\n\t= $2 WHERE id = $1",
		"UPDATE acquisition_targets SET state = 'x',detail=$2 WHERE id = $1",
		"UPDATE acquisition_targets SET (detail, state) = ($2, 'x') WHERE id = $1",
	} {
		if !setsTargetDetail(sql) {
			t.Errorf("not seen as setting detail: %q", sql)
		}
		if missing := detailPairMissing(sql); len(missing) != 3 {
			t.Errorf("%q: the pair missing is %v", sql, missing)
		}
	}
	for _, sql := range []string{
		"UPDATE acquisition_targets SET detail_code = '', detail_data = '{}', detail_proof = '' WHERE id = $1",
		"UPDATE acquisition_targets SET search_detail = $2 WHERE id = $1",
		"UPDATE acquisition_targets SET state = 'x' WHERE a.detail = a.schedule_hold",
	} {
		if setsTargetDetail(sql) {
			t.Errorf("seen as setting detail: %q", sql)
		}
	}
	if sql := "UPDATE acquisition_targets SET detail=$2" + strings.ReplaceAll(pair, " = ", "=") + " WHERE id = $1"; len(detailPairMissing(sql)) != 0 {
		t.Errorf("a statement with its pair is objected to: %q", sql)
	}
	if sql := "UPDATE acquisition_targets SET detail = $2, detail_code = $3, detail_proof = $5"; strings.Join(detailPairMissing(sql), ",") != "detail_data" {
		t.Errorf("the missing data is not named: %v", detailPairMissing(sql))
	}

	// 2. a piece that names neither the table nor a column of it is checked, unless it is listed
	piece := []sqlLiteral{{"a.go:1", "detail = $2"}}
	if problems, seen := detailWriterProblems(piece, nil); seen != 1 || len(problems) != 1 {
		t.Errorf("a piece that sets detail: %d seen, problems %v", seen, problems)
	}
	if problems, _ := detailWriterProblems(piece, map[string]string{"detail = $2": "joined into a statement that sets the pair"}); len(problems) != 0 {
		t.Errorf("a piece in the list: %v", problems)
	}
	if problems, _ := detailWriterProblems(piece, map[string]string{"detail = $9": "gone"}); len(problems) != 2 {
		t.Errorf("an entry no literal holds, and the piece it did not cover: %v", problems)
	}

	// a statement of another table is not the targets', unless it names the targets' as well
	if problems, seen := detailWriterProblems([]sqlLiteral{
		{"b.go:1", "UPDATE target_grabs SET detail = $2 WHERE id = $1"},
		{"b.go:2", "INSERT INTO imports (detail) VALUES ($1) ON CONFLICT (id) DO UPDATE SET detail = EXCLUDED.detail"},
	}, nil); seen != 0 || len(problems) != 0 {
		t.Errorf("statements of other tables: %d seen, %v", seen, problems)
	}
	if problems, seen := detailWriterProblems([]sqlLiteral{
		{"b.go:3", "WITH x AS (UPDATE titles SET y = 1) UPDATE acquisition_targets a SET detail = $2"},
		{"b.go:4", "UPDATE " + "acquisition_targets SET detail=$2"},
		{"b.go:5", " SET detail = $2"},
	}, nil); seen != 3 || len(problems) != 3 {
		t.Errorf("statements of the targets': %d seen, %v", seen, problems)
	}

	// 3. a statement of another package that names the table and sets detail
	for _, sql := range []string{
		"UPDATE acquisition_targets SET detail='x' WHERE id = $1",
		"UPDATE acquisition_targets SET detail = 'x' WHERE id = $1",
	} {
		if !namesTargetsAndSetsDetail(sql) {
			t.Errorf("not objected to: %q", sql)
		}
	}
	if namesTargetsAndSetsDetail("UPDATE acquisition_targets SET state = 'x' WHERE id = $1") || namesTargetsAndSetsDetail("UPDATE titles SET detail = 'x'") {
		t.Error("a statement that sets no detail of the table is objected to")
	}

	// 4. an SQL comment is no part of the statement
	if missing := detailPairMissing("UPDATE acquisition_targets SET detail = $2 -- detail_code = $3, detail_data = $4, detail_proof = $5\n WHERE id = $1"); len(missing) != 3 {
		t.Errorf("a comment that names the pair: missing %v", missing)
	}
	if setsTargetDetail("UPDATE acquisition_targets SET state = 'x' -- detail = $2\n WHERE id = $1") {
		t.Error("a comment that names detail is taken for a statement that sets it")
	}
}
