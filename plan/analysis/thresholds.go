package analysis

import "time"

// Thresholds of the analysis rules (spec 10; the values are left to the
// builder by spec 18, each with its reason).

// EstimateErrorFactor is the factor between actual and estimated rows per
// execution from which an estimate is reported, in both directions (spec 10
// and the Global Constraints).
const EstimateErrorFactor = 10

// MatterRows is the number of rows, actual or estimated, over all
// executions, from which an operator's rows matter. Below it a tenfold error
// costs too little to be worth a line: 10 rows estimated as 1 is noise.
const MatterRows = 10000

// MatterSelfElapsedMs is the self elapsed time from which an operator's time
// matters, in milliseconds: a tenth of a second is where a user starts to
// notice a query, so an operator below it is not where the time went.
const MatterSelfElapsedMs = 100

// MatterLogicalReads is the number of logical reads (8 KB pages) from which
// an operator's reads matter: 10,000 pages is 80 MB read, well above what a
// seek on a correct estimate reads.
const MatterLogicalReads = 10000

// CEGuessBands are the selectivity bands of the optimizer's fixed guesses,
// copied from extract.py 1.6.1 CE_GUESS_BANDS: 30% (inequality), 16.5%
// (between, around 0.155 to 0.175 depending on the model), 10% (equality on
// an unknown value), 9% (LIKE) and 1% (old model equality). An estimate
// falling in one is the fingerprint of a guess, not of statistics.
var CEGuessBands = [][2]float64{
	{0.29, 0.31},
	{0.155, 0.175},
	{0.098, 0.102},
	{0.088, 0.092},
	{0.009, 0.011},
}

// FixedGuessMinCardinality is the table cardinality from which a fixed-guess
// fingerprint is reported: on a table of a few hundred rows any estimate is a
// small round fraction by chance, and a guess there costs nothing.
const FixedGuessMinCardinality = 1000

// LookupManyExecutions is the number of executions from which a key or RID
// lookup is reported: each execution is at least one random page read, and
// from a thousand on a covering index or a scan usually reads less.
const LookupManyExecutions = 1000

// DiscardFraction is the share of its input rows an operator must discard to
// be reported by the residual-scan and late-filter rules: keeping a tenth or
// less means nine rows of ten were read or carried for nothing.
const DiscardFraction = 0.9

// DiscardMinRows is the number of input rows from which a discarding
// operator is reported: discarding 90% of a few hundred rows costs nothing.
const DiscardMinRows = 10000

// NLInnerManyExecutions is the number of executions of a nested loops inner
// side from which it is reported: ten thousand seeks are tens of thousands
// of page reads, where a hash or merge join usually does better.
const NLInnerManyExecutions = 10000

// SkewMinRows is the number of rows of a parallel operator from which its
// thread skew is reported (extract.py ignores a busiest thread under 100
// rows; a share of a few hundred rows is no measurable loss either).
const SkewMinRows = 10000

// SkewEvenFactor is how many times its even share (the rows divided by the
// worker threads) the busiest thread must handle. With two threads only one
// thread doing everything is skew; 55% against 45% is no loss worth a line.
const SkewEvenFactor = 2

// SkewShare is the share of a parallel operator's rows that one thread must
// handle to be reported: past half, the other threads together do less than
// that one, and the operator runs nearly at serial speed.
const SkewShare = 0.5

// MemoryGrantMinKB is the granted memory from which an oversized grant is
// reported, in KB: under 100 MB an unused grant rarely makes another query
// wait for memory.
const MemoryGrantMinKB = 100 * 1024

// MemoryGrantUsedFraction is the share of the grant used under which the
// grant is reported as far above use: a query using a tenth of its grant
// held nine tenths away from the others.
const MemoryGrantUsedFraction = 0.1

// RowGoalFactor is the factor by which actual rows per execution must exceed
// an estimate lowered by a row goal for the row goal to be reported: the same
// factor as an estimate error, the row goal being what made the estimate.
const RowGoalFactor = EstimateErrorFactor

// StatsOldAfter is the age from which statistics are highlighted as old in
// the Overview (spec 9.6): a month without an update is long for a table
// that changes, and the modification count says whether it did.
const StatsOldAfter = 30 * 24 * time.Hour

// StatsModificationMin and StatsModificationFraction: statistics are
// highlighted for their modifications when ModificationCount reaches the
// larger of 500 and a fifth of the table's rows, the auto-update threshold
// of SQL Server before 2016 (500 + 20 %), which still says when the
// histogram describes a different table.
const (
	StatsModificationMin      = 500
	StatsModificationFraction = 0.2
)

// StatsLowSamplingPercent is the sampling rate under which statistics are
// highlighted: below a tenth of the rows a skewed column's histogram often
// misses its frequent values.
const StatsLowSamplingPercent = 10

// SetOptionDefaults are the SET options a session gets from current
// drivers and SSMS alike; a different value is highlighted. ARITHABORT is
// left out: SSMS sets it on and most drivers off, so neither value is the
// default.
var SetOptionDefaults = map[string]string{
	"ANSI_NULLS":              "true",
	"ANSI_PADDING":            "true",
	"ANSI_WARNINGS":           "true",
	"CONCAT_NULL_YIELDS_NULL": "true",
	"QUOTED_IDENTIFIER":       "true",
	"NUMERIC_ROUNDABORT":      "false",
}
