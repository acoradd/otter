/**
 * Follows a drag started on a splitter (pointer events, not HTML5 drag and
 * drop): move gets each pointer position, done runs once on release.
 */
export function dragResize(
  start: PointerEvent,
  move: (e: PointerEvent) => void,
  done: () => void = () => undefined,
): void {
  const onMove = (e: PointerEvent) => move(e);
  const onUp = () => {
    document.removeEventListener('pointermove', onMove);
    document.removeEventListener('pointerup', onUp);
    document.body.classList.remove('resizing');
    done();
  };
  document.addEventListener('pointermove', onMove);
  document.addEventListener('pointerup', onUp);
  document.body.classList.add('resizing');
  start.preventDefault();
}
