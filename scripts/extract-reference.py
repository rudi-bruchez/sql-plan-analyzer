"""Freeze extract.py 1.6.1 self times into testdata (spec section 13, first layer).

Run from the repository root with an isolated interpreter:

    python3 -I scripts/extract-reference.py [extract.py] [plans dir] [output dir]

extract.py is loaded by path and never copied. For every plan under the plans
directory, the script keeps the statements extract.py computes correctly: actual
statements where no exchange has an ancestor with runtime counters (serial
plans, and parallel plans whose only exchange is the root Gather Streams). For
each kept statement it writes own_elapsed_ms and own_cpu_ms of every node, so
the Go test does not need Python. Plans with no kept statement get no file.
"""

import importlib.util
import json
import os
import sys

EXTRACT = os.path.expanduser(
    "~/.claude/plugins/cache/erikdarling/sqlserver-query-plans/1.6.1/"
    "skills/query-plan-analysis/scripts/extract.py"
)
VERSION = "1.6.1"
PLAN_EXT = (".sqlplan", ".sqplan", ".xml")


def load_extract(path):
    spec = importlib.util.spec_from_file_location("extract", path)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def flatten(node):
    out = [node]
    for c in node.children:
        out.extend(flatten(c))
    return out


def eligible(root):
    """Actual, and no exchange below an operator with runtime counters."""
    if not any(n.has_actual for n in flatten(root)):
        return False

    def walk(node, counted_above):
        if node.is_exchange and counted_above:
            return False
        below = counted_above or node.has_actual
        return all(walk(c, below) for c in node.children)

    return walk(root, False)


def main(argv):
    extract_path = argv[1] if len(argv) > 1 else EXTRACT
    plans_dir = argv[2] if len(argv) > 2 else "testdata/plans/sqlserver"
    out_dir = argv[3] if len(argv) > 3 else "testdata/expected/extract"
    ex = load_extract(extract_path)

    rels = []
    for d, _, files in os.walk(plans_dir):
        for f in files:
            if f.lower().endswith(PLAN_EXT):
                rels.append(os.path.relpath(os.path.join(d, f), plans_dir).replace(os.sep, "/"))
    rels.sort()

    os.makedirs(out_dir, exist_ok=True)
    plans = statements = nodes = 0
    for rel in rels:
        try:
            root_el = ex.load_plan(os.path.join(plans_dir, rel))
        except Exception as e:  # not a plan: nothing to freeze
            print(f"skip {rel}: {e}", file=sys.stderr)
            continue
        stmts = {}
        for el in root_el.iter():
            if ex.tag(el) != "StmtSimple":
                continue
            qp = el.find(ex.NS + "QueryPlan")
            relop = qp.find(ex.NS + "RelOp") if qp is not None else None
            if relop is None:
                continue
            root = ex.Node(relop)
            if not eligible(root):
                continue
            sid = el.get("StatementId", "?")
            if sid in stmts:
                raise SystemExit(f"{rel}: StatementId {sid} appears twice among eligible statements")
            stmts[sid] = {
                n.node_id: {"selfElapsedMs": ex.own_elapsed_ms(n), "selfCpuMs": ex.own_cpu_ms(n)}
                for n in flatten(root)
            }
            nodes += len(stmts[sid])
        if not stmts:
            continue
        name = rel.replace("/", "__") + ".json"
        doc = {"plan": rel, "extractVersion": VERSION, "statements": stmts}
        with open(os.path.join(out_dir, name), "w", encoding="utf-8") as f:
            json.dump(doc, f, indent=1, sort_keys=True)
            f.write("\n")
        plans += 1
        statements += len(stmts)
    print(f"wrote {plans} plans, {statements} statements, {nodes} nodes to {out_dir}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
