export interface VisualEffectsOptions {
  /** Attribute/class prefix, defaults to "kui-". */
  prefix?: string;
  /** Maximum card 3D tilt angle in degrees. Defaults to 2.5. */
  maxTiltDeg?: number;
  /** Disable tilt/animations when prefers-reduced-motion is active. */
  respectReducedMotion?: boolean;
}

export interface PointerCoords {
  x: number;
  y: number;
  rx: number;
  ry: number;
}

/**
 * Computes pointer spotlight coordinates and subtle 3D tilt angles
 * relative to a card bounding rect.
 */
export function computeCardPointerMetrics(
  clientX: number,
  clientY: number,
  rect: { left: number; top: number; width: number; height: number },
  maxTiltDeg = 2.5,
): PointerCoords {
  const width = rect.width || 1;
  const height = rect.height || 1;
  const x = clientX - rect.left;
  const y = clientY - rect.top;
  const nx = (x / width) * 2 - 1;
  const ny = (y / height) * 2 - 1;
  const rx = Math.max(-maxTiltDeg, Math.min(maxTiltDeg, -ny * maxTiltDeg));
  const ry = Math.max(-maxTiltDeg, Math.min(maxTiltDeg, nx * maxTiltDeg));
  return {
    x: Math.round(x * 10) / 10 || 0,
    y: Math.round(y * 10) / 10 || 0,
    rx: Math.round(rx * 100) / 100 || 0,
    ry: Math.round(ry * 100) / 100 || 0,
  };
}

/** Smooth cubic ease-out for telemetry counters. */
export function easeOutCubic(progress: number): number {
  const t = Math.max(0, Math.min(1, progress));
  return 1 - Math.pow(1 - t, 3);
}
