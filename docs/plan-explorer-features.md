# Plan Explorer features

Survey of December 4, 2026, based on the official SolarWinds documentation (the version integrated into SQL Sentry, whose interface is that of the free Plan Explorer):

- https://documentation.solarwinds.com/en/success_center/sqlsentry/content/planexplorer/results.htm
- https://documentation.solarwinds.com/en/success_center/sqlsentry/content/planexplorer/integrated-planexplorer-overview.htm
- https://documentation.solarwinds.com/en/success_center/sqlsentry/content/planexplorer/index-analysis.htm
- https://documentation.solarwinds.com/en/success_center/sqlsentry/content/planexplorer/live-query-profile.htm

Serves as a reference for docs/SPEC.md. Features that require a connection to a server are flagged.

## Screen layout

Three areas, synchronized with each other:

1. Statement tree (top).
2. Query information: text, plan XML (center).
3. Plan details: diagram and grid tabs (bottom).

All tabs can be detached, docked elsewhere, or floated in a separate window, so the diagram can be viewed next to any grid. Two default layouts: horizontal (short query, wide plan) and vertical (long query). The layout is kept and can be saved.

Synchronization: selecting a statement updates all areas; selecting an operator in one tab selects it in all the others, diagram included.

## Statement tree

- Tree of the whole call stack: statements, `IF`, `WHILE`, nested procedures, dynamic SQL (free version: flat list; full stack in the PRO version).
- Per statement: estimated cost (total, CPU, I/O), estimated rows, and actual values alongside when the plan is an actual plan. Large gaps between estimated and actual are highlighted.
- Selecting an `IF`, a `WHILE` or an `EXEC` shows the plan filtered from that point.
- Column sorting: the most expensive statements rise to the top.
- Menu: expand the subtree, expand all, collapse all, copy (cell, row, all).

## Text and XML

- Syntax-colored query text (T-SQL), can be saved as `.sql`.
- Plan XML, can be saved as `.sqlplan`; a plan XML can be pasted to open it.
- Selecting a statement in the text selects the statement and its plan, and vice versa.
- "Command Text" tab to edit the query and request a plan again (connection required).

## Plan diagram

- Layout more compact than SSMS; labels that do not truncate object names ("full names" option).
- Cost displayed above each node, with a color scale from pale yellow to red.
- Costs by CPU, by I/O, or CPU + I/O (default); estimated or actual costs; cost of the node alone or cumulated with its children (the cumulative view shows the heaviest subtrees).
- Arrow thickness based on rows or on data volume (MB), with the value written above the arrow.
- Toolbar: zoom from 6% to 400% (Ctrl + wheel), node filter by cost, link stretching, level flattening, several layout modes, link style, 90° rotation, automatic fit, reset to default settings.
- Menu: nested procedures, expression expansion, copy of the output list, missing index detail, expansion of all subnodes.
- Visual settings are saved with the session.

## Detail tabs

### Plan Tree

The plan as a tabular, expandable tree, with its measures in columns. A column chooser (right-click on the header) gives access to the other attributes. Large gaps between estimated and actual are highlighted, as are suspect operations (scans, bookmark lookups). Copy cell, row, all.

### Top Operations

Sortable list of all operations, sorted by default by descending total cost. Recommended for very large plans. Same column chooser and same copy.

### Query Columns

For each column used by the query: the operation that reads it, the index, the estimated rows. Columns of the same operation are grouped (thick separator bar), and the indexes used and the key lookup or RID lookup columns are in orange. Used to spot non-covering indexes.

### Join Diagram

Present if the query has joins. Tables and join columns only, going through views down to the base tables.

### Parameters

Compile-time values, and runtime values on an actual plan, to spot parameter sniffing. Tab absent if there is no parameter.

### Expressions

Present if the plan has expressions (`Expr1004`, etc.): operator, short name, expanded form, expressions that reference it and that it references. Shows repeated computations.

### Table I/O

Actual plan only: reads broken down by object.

### Wait Stats

Actual plan with waits: wait type, wait time, signal time.

## Server-bound features

Out of scope for a tool that reads files, noted for the record:

- Index Analysis: grid of the table's columns (statistics, sort, predicate) crossed with each existing index, colored according to whether the index covers or not; score per index; statistics histogram with the tipping zone between seek and scan; parameter values to test. Requires running the query from Plan Explorer.
- Live Query Profile: capture and replay of the execution as it happens.
- Plan History and `.pesession` sessions: history of a query's plans.
- Index modification, statistics update.
- Deadlock viewer.
