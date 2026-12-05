import { expect, it } from 'vitest';
import { tokenize } from './sql';

it('gives back the text exactly when the tokens are joined', () => {
  for (const text of [
    "SELECT имя, 'Привет' FROM dbo.Клиенты WHERE город = N'Москва'",
    "SELECT 1\r\nFROM t -- note\r\nWHERE x = @p\r\n",
    "SELECT 'unterminated FROM t WHERE a = 1",
    '/* unterminated comment SELECT 1',
  ]) {
    expect(tokenize(text).map((t) => t.text).join('')).toBe(text);
  }
});
