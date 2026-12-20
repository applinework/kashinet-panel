import { useEffect, useRef } from 'react';
import { mountCrimsonEye } from './crimsonEyeEngine';

export default function CrimsonEyeBackground() {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    return mountCrimsonEye(canvas);
  }, []);

  return (
    <canvas
      ref={canvasRef}
      className="crimson-eye-canvas"
      aria-hidden="true"
    />
  );
}
