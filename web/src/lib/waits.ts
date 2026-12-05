// One-line meanings of the common wait types (spec 9.6). A static table:
// the text the Overview shows next to a wait, nothing computed.

const EXACT: Record<string, string> = {
  CXPACKET: 'Parallel threads waiting on each other at an exchange: uneven work between threads or a slow producer.',
  CXCONSUMER: 'A consumer thread of an exchange waiting for rows from its producers; usually benign.',
  CXSYNC_PORT: 'Threads synchronizing at an exchange port (opening, closing, setup); adds up over threads.',
  CXSYNC_CONSUMER: 'Threads synchronizing on the consumer side of an exchange.',
  RESOURCE_SEMAPHORE: 'Waiting for a memory grant: other queries hold the memory, or the request is large.',
  SOS_SCHEDULER_YIELD: 'A thread gave up the CPU after its quantum and waited to run again: CPU pressure or long CPU work.',
  ASYNC_NETWORK_IO: 'SQL Server waiting for the client to read the rows: a slow client or a large result.',
  IO_COMPLETION: 'Waiting for a non-data-page I/O, such as tempdb spills, sort runs or log reads.',
  MEMORY_ALLOCATION_EXT: 'Allocating memory from the memory manager; usually short.',
  RESERVED_MEMORY_ALLOCATION_EXT: 'Allocating memory reserved by the memory grant; usually short.',
  WRITELOG: 'Waiting for the transaction log to be written to disk at commit.',
};

// The batch mode hash table waits (HT*), named exactly: a prefix "HT" would
// also match unrelated types such as HTTP_START.
for (const t of ['HTBUILD', 'HTDELETE', 'HTMEMO', 'HTREINIT', 'HTREPARTITION']) {
  EXACT[t] = 'Batch mode hash table work (build, delete, memory, repartition) synchronizing between threads.';
}

const PREFIXES: [string, string][] = [
  ['PAGEIOLATCH_', 'Waiting for a data page to be read from disk into the buffer pool.'],
  ['LCK_M_', 'Waiting for a lock held by another session (blocking).'],
  ['BP', 'Batch mode bitmap or batch processing synchronization between threads.'],
];

/** The meaning of a wait type, or null when the table has none. */
export function waitMeaning(type: string): string | null {
  // Own keys only: a plan's WaitType is untrusted text ("toString").
  if (Object.hasOwn(EXACT, type)) return EXACT[type];
  for (const [p, m] of PREFIXES) if (type.startsWith(p)) return m;
  return null;
}
