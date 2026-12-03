import { useEffect, useRef, useState, type PointerEvent } from 'react';
import type { Point, Quad } from './perspective';

const HANDLE = 14;
const HIT = 32;

/**
 * Shows the page image on a canvas with four draggable corner handles (pointer events,
 * so mouse and touch work). Corners are in source image pixels.
 */
export const CornerEditor = ({ source, quad, onChange }: { source: HTMLCanvasElement; quad: Quad; onChange: (q: Quad) => void }) => {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const wrapRef = useRef<HTMLDivElement>(null);
  const [scale, setScale] = useState(1);
  const drag = useRef<number | null>(null);

  // Fit the canvas into the available width (and 65% of the viewport height).
  useEffect(() => {
    const fitCanvas = () => {
      const w = wrapRef.current?.clientWidth ?? source.width;
      const maxH = window.innerHeight * 0.65;
      setScale(Math.min(w / source.width, maxH / source.height, 1));
    };
    fitCanvas();
    window.addEventListener('resize', fitCanvas);
    return () => window.removeEventListener('resize', fitCanvas);
  }, [source]);

  useEffect(() => {
    const c = canvasRef.current;
    if (!c) return;
    c.width = Math.round(source.width * scale);
    c.height = Math.round(source.height * scale);
    const ctx = c.getContext('2d');
    if (!ctx) return;
    ctx.drawImage(source, 0, 0, c.width, c.height);
    const pts = quad.map((p) => ({ x: p.x * scale, y: p.y * scale }));
    ctx.fillStyle = 'rgba(124, 58, 237, 0.15)';
    ctx.strokeStyle = '#7c3aed';
    ctx.lineWidth = 2;
    ctx.beginPath();
    pts.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
    ctx.closePath();
    ctx.fill();
    ctx.stroke();
    for (const p of pts) {
      ctx.beginPath();
      ctx.arc(p.x, p.y, HANDLE, 0, Math.PI * 2);
      ctx.fillStyle = 'rgba(255,255,255,0.85)';
      ctx.fill();
      ctx.stroke();
    }
  }, [source, quad, scale]);

  const toImage = (e: PointerEvent<HTMLCanvasElement>): Point => {
    const r = e.currentTarget.getBoundingClientRect();
    const x = ((e.clientX - r.left) / r.width) * source.width;
    const y = ((e.clientY - r.top) / r.height) * source.height;
    return { x: Math.min(Math.max(x, 0), source.width), y: Math.min(Math.max(y, 0), source.height) };
  };

  const down = (e: PointerEvent<HTMLCanvasElement>) => {
    const p = toImage(e);
    const hit = HIT / scale;
    let best = -1;
    let bestD = Infinity;
    quad.forEach((q, i) => {
      const d = Math.hypot(q.x - p.x, q.y - p.y);
      if (d < bestD) {
        bestD = d;
        best = i;
      }
    });
    if (best >= 0 && bestD <= hit) {
      drag.current = best;
      e.currentTarget.setPointerCapture(e.pointerId);
    }
  };

  const move = (e: PointerEvent<HTMLCanvasElement>) => {
    if (drag.current === null) return;
    const p = toImage(e);
    const next = quad.map((q, i) => (i === drag.current ? p : q)) as Quad;
    onChange(next);
  };

  const up = () => {
    drag.current = null;
  };

  return (
    <div ref={wrapRef} className="w-full flex justify-center">
      <canvas ref={canvasRef} className="touch-none select-none rounded border border-stone-200" onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={up} />
    </div>
  );
};
