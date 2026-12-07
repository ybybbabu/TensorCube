import { useEffect, useRef, useState } from "react";

type BackdropMode = "grid" | "tensor" | "field";
const modes: BackdropMode[] = ["grid", "tensor", "field"];

export function LoginBackdrop() {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const [mode, setMode] = useState<BackdropMode>("grid");
  const modeRef = useRef(mode);

  useEffect(() => { modeRef.current = mode; }, [mode]);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (typeof navigator !== "undefined" && /jsdom/i.test(navigator.userAgent)) return;
    const context = canvas?.getContext("2d");
    if (!canvas || !context) return;
    const particles = Array.from({ length: 110 }, (_, index) => ({
      x: ((index * 73) % 997) / 997,
      y: ((index * 151) % 991) / 991,
      speed: 0.000015 + (index % 7) * 0.000006,
      size: 0.8 + (index % 4) * 0.45,
      phase: index * 1.73,
    }));
    let width = 0;
    let height = 0;
    let frame = 0;
    let animationFrame = 0;

    const resize = () => {
      const ratio = Math.min(window.devicePixelRatio || 1, 2);
      const bounds = canvas.getBoundingClientRect();
      width = Math.max(1, bounds.width);
      height = Math.max(1, bounds.height);
      canvas.width = Math.round(width * ratio);
      canvas.height = Math.round(height * ratio);
      context.setTransform(ratio, 0, 0, ratio, 0, 0);
    };
    const draw = () => {
      frame += 1;
      const time = frame * 16;
      context.clearRect(0, 0, width, height);
      const background = context.createLinearGradient(0, 0, width, height);
      background.addColorStop(0, "#dce8f8");
      background.addColorStop(0.5, "#eef0fb");
      background.addColorStop(1, "#e8def6");
      context.fillStyle = background;
      context.fillRect(0, 0, width, height);
      if (modeRef.current === "grid") drawGrid(context, width, height, time);
      if (modeRef.current === "tensor") drawTensor(context, width, height, time);
      if (modeRef.current === "field") drawField(context, particles, width, height, time);
      animationFrame = window.requestAnimationFrame(draw);
    };
    resize();
    draw();
    window.addEventListener("resize", resize);
    return () => {
      window.cancelAnimationFrame(animationFrame);
      window.removeEventListener("resize", resize);
    };
  }, []);

  const cycleMode = () => setMode((current) => modes[(modes.indexOf(current) + 1) % modes.length]);
  return (
    <canvas
      ref={canvasRef}
      className="login-backdrop"
      role="button"
      tabIndex={0}
      aria-label="Change login background effect"
      title="Click to change background effect"
      onClick={cycleMode}
      onKeyDown={(event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          cycleMode();
        }
      }}
    />
  );
}

type Particle = { x: number; y: number; speed: number; size: number; phase: number };
type TensorPoint = { x: number; y: number; radius: number };

type CurvePoint = { x: number; y: number };

function tensorCurve(from: CurvePoint, to: CurvePoint, layerIndex: number, sourceIndex: number, targetIndex: number) {
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  const bow = ((sourceIndex * 3 + targetIndex * 5 + layerIndex) % 9 - 4) * 5;
  return {
    control1: { x: from.x + dx * 0.32, y: from.y + dy * 0.22 + bow },
    control2: { x: from.x + dx * 0.68, y: from.y + dy * 0.78 - bow },
  };
}

function cubicPoint(from: CurvePoint, control1: CurvePoint, control2: CurvePoint, to: CurvePoint, progress: number) {
  const inverse = 1 - progress;
  return {
    x: inverse ** 3 * from.x + 3 * inverse ** 2 * progress * control1.x + 3 * inverse * progress ** 2 * control2.x + progress ** 3 * to.x,
    y: inverse ** 3 * from.y + 3 * inverse ** 2 * progress * control1.y + 3 * inverse * progress ** 2 * control2.y + progress ** 3 * to.y,
  };
}

function drawCurveSegment(context: CanvasRenderingContext2D, from: CurvePoint, control1: CurvePoint, control2: CurvePoint, to: CurvePoint, start: number, end: number) {
  const steps = 12;
  context.beginPath();
  const first = cubicPoint(from, control1, control2, to, start);
  context.moveTo(first.x, first.y);
  for (let index = 1; index <= steps; index += 1) {
    const progress = start + (end - start) * (index / steps);
    const point = cubicPoint(from, control1, control2, to, progress);
    context.lineTo(point.x, point.y);
  }
  context.stroke();
}

function drawTensor(context: CanvasRenderingContext2D, width: number, height: number, time: number) {
  const seconds = time * 0.001;
  const layerCount = 5;
  const layerNodeCounts = [5, 10, 10, 5, 5];
  const left = width * 0.035;
  const right = width * 0.965;
  const top = height * 0.065;
  const bottom = height * 0.935;
  const layerGap = (right - left) / (layerCount - 1);
  const layerPoints: TensorPoint[][] = Array.from({ length: layerCount }, (_, layerIndex) => {
    const centerX = left + layerIndex * layerGap;
    const nodeCount = layerNodeCounts[layerIndex];
    const rowGap = (bottom - top) / (nodeCount - 1);
    return Array.from({ length: nodeCount }, (_, index) => ({
      x: centerX,
      y: top + index * rowGap,
      radius: layerIndex % 3 === 1 ? 1.9 : 1.55,
    }));
  });

  context.save();
  context.lineCap = "round";
  context.lineJoin = "round";

  // Every node connects to every node in the next layer with a smooth curved path.
  for (let layerIndex = 0; layerIndex < layerPoints.length - 1; layerIndex += 1) {
    const source = layerPoints[layerIndex];
    const target = layerPoints[layerIndex + 1];
    source.forEach((from, sourceIndex) => {
      target.forEach((to, targetIndex) => {
        const { control1, control2 } = tensorCurve(from, to, layerIndex, sourceIndex, targetIndex);
        const weight = 0.018 + ((sourceIndex + targetIndex + layerIndex) % 5) * 0.004;
        context.strokeStyle = `rgba(${layerIndex === 1 ? "91, 58, 165" : "38, 84, 155"}, ${weight})`;
        context.lineWidth = 0.8;
        context.beginPath();
        context.moveTo(from.x, from.y);
        context.bezierCurveTo(control1.x, control1.y, control2.x, control2.y, to.x, to.y);
        context.stroke();
      });
    });
  }

  // Short luminous trails move through one layer at a time, then hand off to the next layer.
  const transitionCount = layerPoints.length - 1;
  const transitionDuration = 3.6;
  const transitionPosition = seconds / transitionDuration;
  const activeLayer = Math.floor(transitionPosition) % transitionCount;
  const layerProgress = transitionPosition % 1;
  const source = layerPoints[activeLayer];
  const target = layerPoints[activeLayer + 1];
  if (layerProgress > 0) {
    context.lineCap = "butt";
    for (let sourceIndex = 0; sourceIndex < source.length; sourceIndex += 1) {
      for (let targetIndex = 0; targetIndex < target.length; targetIndex += 1) {
        const from = source[sourceIndex];
        const to = target[targetIndex];
        const { control1, control2 } = tensorCurve(from, to, activeLayer, sourceIndex, targetIndex);
        const trailLength = 0.16;
        const trailStart = Math.max(0, layerProgress - trailLength);
        context.strokeStyle = "rgba(255, 255, 255, 0.82)";
        context.lineWidth = 0.8;
        context.shadowColor = "rgba(255, 255, 255, 0.9)";
        context.shadowBlur = 5;
        drawCurveSegment(context, from, control1, control2, to, trailStart, layerProgress);
        context.shadowBlur = 0;
      }
    }
  }
  context.lineCap = "round";

  layerPoints.forEach((points, layerIndex) => {
    points.forEach((point, pointIndex) => {
      const activity = 0.5 + Math.sin(seconds * 0.7 + layerIndex * 1.8 + pointIndex * 0.9) * 0.18;
      context.fillStyle = layerIndex === 1 || layerIndex === 2 ? `rgba(177, 145, 248, ${activity})` : `rgba(105, 181, 239, ${activity})`;
      context.shadowColor = layerIndex === 1 || layerIndex === 2 ? "rgba(135, 84, 232, 0.55)" : "rgba(48, 132, 220, 0.45)";
      context.shadowBlur = 8;
      context.beginPath();
      context.arc(point.x, point.y, point.radius, 0, Math.PI * 2);
      context.fill();
      context.shadowBlur = 0;
    });
  });
  context.restore();
}

function drawField(context: CanvasRenderingContext2D, particles: Particle[], width: number, height: number, time: number) {
  const offsetX = 0;
  const offsetY = 0;
  context.lineWidth = 1;
  for (let index = -12; index <= 12; index += 1) {
    const y = height * 0.52 + index * 28 + offsetY;
    context.strokeStyle = `rgba(71, 111, 202, ${0.12 + (12 - Math.abs(index)) * 0.007})`;
    context.beginPath();
    context.moveTo(0, y);
    context.quadraticCurveTo(width * 0.5, y - Math.sin(time * 0.001 + index) * 24, width, y);
    context.stroke();
  }
  for (let index = -16; index <= 16; index += 1) {
    const x = width * 0.5 + index * 42 + offsetX;
    context.strokeStyle = "rgba(115, 88, 199, 0.14)";
    context.beginPath();
    context.moveTo(x, height);
    context.quadraticCurveTo(x + Math.sin(time * 0.0008 + index) * 32, height * 0.45, width * 0.5 + index * 18, 0);
    context.stroke();
  }
  particles.slice(0, 48).forEach((particle, index) => {
    const x = ((particle.x + time * particle.speed * 1.8) % 1) * width;
    const y = (particle.y * 0.72 + 0.13 + Math.sin(time * 0.001 + particle.phase) * 0.035) * height;
    context.fillStyle = index % 4 === 0 ? "#7358c7" : "#3774c5";
    context.fillRect(x, y, 1.5, 1.5);
  });
}

function drawGrid(context: CanvasRenderingContext2D, width: number, height: number, time: number) {
  const vanishingX = width * 0.5;
  const horizonY = height * 0.4;
  const pulse = 0.88 + Math.sin(time * 0.00045) * 0.08;
  context.lineWidth = 1;
  for (let index = -18; index <= 18; index += 1) {
    const endX = width * 0.5 + index * (width / 15);
    context.strokeStyle = `rgba(71, 111, 202, ${0.08 * pulse})`;
    context.beginPath();
    context.moveTo(vanishingX, horizonY);
    context.lineTo(endX, height);
    context.stroke();
  }
  for (let index = 0; index < 15; index += 1) {
    const progress = (index + 1) / 15;
    const y = horizonY + (height - horizonY) * Math.pow(progress, 1.65);
    const alpha = (0.07 + (1 - progress) * 0.13) * pulse;
    context.strokeStyle = `rgba(115, 88, 199, ${alpha})`;
    context.beginPath();
    context.moveTo(0, y);
    context.lineTo(width, y);
    context.stroke();
  }
  const glow = context.createRadialGradient(vanishingX, horizonY, 0, vanishingX, horizonY, width * 0.46);
  glow.addColorStop(0, "rgba(115, 88, 199, 0.16)");
  glow.addColorStop(1, "rgba(115, 88, 199, 0)");
  context.fillStyle = glow;
  context.fillRect(0, 0, width, height);
}
