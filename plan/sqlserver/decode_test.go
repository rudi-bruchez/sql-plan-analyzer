package sqlserver

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
	"unicode/utf16"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
)

// encodeUTF16 encodes s as UTF-16 in the given byte order, with or without a
// byte order mark.
func encodeUTF16(s string, order binary.AppendByteOrder, mark bool) []byte {
	var out []byte
	if mark {
		out = order.AppendUint16(out, 0xFEFF)
	}
	for _, u := range utf16.Encode([]rune(s)) {
		out = order.AppendUint16(out, u)
	}
	return out
}

const prolog16 = "<?xml version=\"1.0\" encoding=\"utf-16\"?>\r\n"

func TestDecodeEncodings(t *testing.T) {
	raw, err := os.ReadFile(testcorpus.Find(t, "batch mode.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(want, []byte("<ShowPlanXML")) {
		t.Fatalf("Decode of the original does not start with the root element: %q", want[:40])
	}
	text := string(want)
	variants := map[string][]byte{
		"UTF-16 LE with mark":    encodeUTF16(prolog16+text, binary.LittleEndian, true),
		"UTF-16 LE without mark": encodeUTF16(prolog16+text, binary.LittleEndian, false),
		"UTF-16 BE with mark":    encodeUTF16(prolog16+text, binary.BigEndian, true),
		"UTF-8 with mark":        append([]byte{0xEF, 0xBB, 0xBF}, []byte("<?xml version=\"1.0\" encoding=\"utf-8\"?>\r\n"+text)...),
		"UTF-8 declaring utf-16": []byte(prolog16 + text),
	}
	for name, in := range variants {
		got, err := Decode(in)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: Decode differs from the original (%d bytes, want %d)", name, len(got), len(want))
		}
	}
}

const nonASCIIObject = "[dbo].[Заказы_订单_été]"

const minimalPlan = `<?xml version="1.0" encoding="utf-16"?>
<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.6" Build="16.0.4250.1">
<BatchSequence><Batch><Statements>
<StmtSimple StatementId="1" StatementText="SELECT * FROM dbo.Заказы_订单_été" StatementType="SELECT" StatementSubTreeCost="0.0032831">
<QueryPlan CachedPlanSize="16" CompileTime="0" CompileCPU="0" CompileMemory="88">
<RelOp NodeId="0" PhysicalOp="Table Scan" LogicalOp="Table Scan" EstimateRows="1" EstimateIO="0.003125" EstimateCPU="0.0001581" AvgRowSize="11" EstimatedTotalSubtreeCost="0.0032831" TableCardinality="0" Parallel="0" EstimateRebinds="0" EstimateRewinds="0" EstimatedExecutionMode="Row">
<OutputList/>
<TableScan Ordered="0" ForcedIndex="0" ForceScan="0" NoExpandHint="0" Storage="RowStore">
<DefinedValues/>
<Object Schema="[dbo]" Table="[Заказы_订单_été]" IndexKind="Heap" Storage="RowStore"/>
</TableScan>
</RelOp>
</QueryPlan>
</StmtSimple>
</Statements></Batch></BatchSequence>
</ShowPlanXML>`

func TestDecodeNonASCII(t *testing.T) {
	inputs := map[string][]byte{
		"UTF-16 LE": encodeUTF16(minimalPlan, binary.LittleEndian, true),
		"UTF-8":     []byte(minimalPlan),
	}
	for name, in := range inputs {
		p, err := Read(bytes.NewReader(in), name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(p.Statements) != 1 || len(p.Statements[0].Nodes) != 1 {
			t.Fatalf("%s: want one statement with one node, got %+v", name, p.Statements)
		}
		if got := p.Statements[0].Nodes[0].Object; got != nonASCIIObject {
			t.Errorf("%s: Object = %q, want %q", name, got, nonASCIIObject)
		}
		if got := p.Statements[0].Text; got != "SELECT * FROM dbo.Заказы_订单_été" {
			t.Errorf("%s: Text = %q", name, got)
		}
	}
}
