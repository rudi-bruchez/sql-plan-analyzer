# Lab plans captured for Task 0

Captured on 5 December 2026 on `sql2022` (SQL Server 2022 CU26), database `spa_lab_capture` (compatibility level 160, Query Store on), dropped after capture. Table `dbo.Orders`, 1,700,000 rows, `CustomerId` skewed (1,500,000 rows for customer 1, one row for each other value). Actual plans (`SET STATISTICS XML ON`) except `batch_comments.sqlplan` (estimated) and `psp_dispatcher.sqlplan` (the cached parent plan, from `sys.dm_exec_query_plan`).

| File | What it shows | Names found in the XML |
|---|---|---|
| `scalar_udf.sqlplan` | a non-inlined scalar UDF (`WITH INLINE = OFF`) called per row | `QueryTimeStats/@UdfElapsedTime` (69), `@UdfCpuTime` (69) |
| `noexpand.sqlplan` | an indexed view read with `WITH (NOEXPAND)` | `IndexScan/@NoExpandHint="1"`, the `Object` being the view's clustered index |
| `use_plan.sqlplan` | `OPTION (USE PLAN N'...')` | `QueryPlan/@UsePlan="1"` |
| `forced_qs.sqlplan` | a plan forced by Query Store (`sp_query_store_force_plan`) | `QueryPlan/@UsePlan="1"`, the same attribute as USE PLAN: the plan cannot tell the two apart |
| `qs_hint.sqlplan` | a Query Store hint (`sp_query_store_set_hints`, `OPTION (MAXDOP 1)`) | `StmtSimple/@QueryStoreStatementHintId`, `@QueryStoreStatementHintText`, `@QueryStoreStatementHintSource` ("User") |
| `plan_guide.sqlplan` | a SQL plan guide | `StmtSimple/@PlanGuideDB`, `@PlanGuideName` |
| `psp_dispatcher.sqlplan` | the parameter sensitive plan dispatcher (cached parent plan) | `StmtSimple/@StatementType="MULTIPLE PLAN"`, element `Dispatcher` with `ParameterSensitivePredicate/@LowBoundary`, `@HighBoundary`; no operator tree |
| `psp_variant.sqlplan` | one variant of that query, executed | `QueryPlan/@QueryVariantID`, the `Dispatcher` element, and `option (PLAN PER VALUE(...))` appended to the statement text |
| `batch_comments.sqlplan` + `batch_comments.sql` | three statements with comments between them, the first auto-parameterized | estimated plan: no `StatementParameterizationType`; the auto-parameterized statement has `@ParameterizedText` |
| `batch_comments_qs.txt` | `query_sql_text` of the three statements from Query Store, each followed by a line `GO` | the auto-parameterized one has the leading parameter list `(@1 tinyint)` |

## Auto-parameterization

Measured: `StatementParameterizationType` is `2` for an auto-parameterized statement in an actual plan, `1` for a statement parameterized by `sp_executesql`, `0` otherwise. An estimated plan does not carry the attribute; the auto-parameterized statement then has `ParameterizedText`. A statement is auto-parameterized when the type is `2`, or when the type is absent and `ParameterizedText` is present.

The `BETWEEN` statement of the batch was not auto-parameterized (full optimization), contrary to the spec's example; the first statement is.
