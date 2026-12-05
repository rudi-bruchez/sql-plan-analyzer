// Dragging a splitter: calls onSize with the new size while the pointer
// moves, from the size at the start plus the distance moved along the axis.
// sign is -1 when the panel grows as the pointer moves left or up.

export function dragSize(
  e: PointerEvent,
  axis: 'x' | 'y',
  start: number,
  sign: 1 | -1,
  min: number,
  onSize: (n: number) => void,
): void {
  e.preventDefault();
  const origin = axis === 'x' ? e.clientX : e.clientY;
  const target = e.currentTarget as HTMLElement;
  target.setPointerCapture?.(e.pointerId);
  const move = (m: PointerEvent) => {
    const pos = axis === 'x' ? m.clientX : m.clientY;
    onSize(Math.max(min, Math.round(start + sign * (pos - origin))));
  };
  const up = () => {
    target.removeEventListener('pointermove', move);
    target.removeEventListener('pointerup', up);
    target.removeEventListener('pointercancel', up);
  };
  target.addEventListener('pointermove', move);
  target.addEventListener('pointerup', up);
  target.addEventListener('pointercancel', up);
}
