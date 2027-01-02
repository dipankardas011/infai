import { type MouseEvent, type PointerEvent, type RefObject, useRef } from "react";

// Drag the map with a mouse.
export function usePan(scroller: RefObject<HTMLDivElement | null>) {
  const drag = useRef<{ x: number; y: number; left: number; top: number; moved: boolean }>(undefined);
  const dragged = useRef(false);

  return {
    onPointerDown: (e: PointerEvent) => {
      dragged.current = false;
      // Touch scrolls by itself.
      if (e.button !== 0 || e.pointerType !== "mouse") return;
      const el = scroller.current!;
      drag.current = { x: e.clientX, y: e.clientY, left: el.scrollLeft, top: el.scrollTop, moved: false };
    },
    onPointerMove: (e: PointerEvent) => {
      const from = drag.current;
      if (!from) return;
      if (!(e.buttons & 1)) return void (drag.current = undefined);
      const [dx, dy] = [e.clientX - from.x, e.clientY - from.y];
      if (!from.moved && Math.hypot(dx, dy) < 5) return;
      if (!from.moved) scroller.current!.setPointerCapture(e.pointerId);
      from.moved = dragged.current = true;
      scroller.current!.scrollTo(from.left - dx, from.top - dy);
    },
    onPointerUp: () => void (drag.current = undefined),
    // The click that ends a drag picks nothing.
    onClickCapture: (e: MouseEvent) => {
      if (dragged.current && e.detail) e.stopPropagation();
    },
  };
}
