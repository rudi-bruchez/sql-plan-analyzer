import { describe, expect, it } from 'vitest';
import { readMessage, windowAction } from './channel';

describe('channel', () => {
  it('readMessage keeps the plan version of a selection', () => {
    expect(readMessage({ type: 'selection', plan: '1', statement: 0, version: 3 })).toEqual({
      type: 'selection', plan: '1', statement: 0, version: 3, initial: false,
    });
    expect(readMessage({ type: 'selection', plan: '1', statement: 0, version: 'x' })).toBeNull();
  });

  it('the text window loads the text again when the main page reloaded the plan', () => {
    const sel = (plan: string, version: number, initial = false) =>
      ({ type: 'selection', plan, statement: 0, version, initial }) as const;
    // First message for the plan shown: adopt its version.
    expect(windowAction({ plan: '1', version: null }, sel('1', 2, true))).toBe('select');
    expect(windowAction({ plan: '1', version: 2 }, sel('1', 2))).toBe('select');
    // The main page reloaded the plan: its text may have changed.
    expect(windowAction({ plan: '1', version: 2 }, sel('1', 3))).toBe('load');
    // Another plan: follow it, unless it is the answer to the window's hello.
    expect(windowAction({ plan: '1', version: 2 }, sel('2', 2))).toBe('load');
    expect(windowAction({ plan: '1', version: null }, sel('2', 2, true))).toBe('ignore');
    expect(windowAction({ plan: '1', version: 2 }, { type: 'hello' })).toBe('ignore');
  });
});
