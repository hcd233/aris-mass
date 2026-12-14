// 复用上游 Switch / Checkbox 的设计单位和专用渲染器。Base UI 持有焦点、禁用和选中状态。
import { drawTrack, roundRect, scaleOptics } from "@/components/liquid-glass/controls/glass/draw";
import {
  PRESS,
  pressedLens,
  saturate,
  sliderOptics,
  stepSpring,
} from "@/components/liquid-glass/controls/glass/physics";
import {
  getGlassRuntime,
  type GlassViewSpec,
} from "@/components/liquid-glass/controls/glass/runtime";

const SWITCH = { width: 137, height: 60, margin: 60, top: 50, bottom: 130, unit: 20 / 60 };
const CHECKBOX = { width: 100, height: 100, margin: 40, top: 40, bottom: 120, unit: 18 / 100 };

/** 拖回原侧（或未越过中点）时取消随后的一次点击。 */
export function cancelsClick(position: number | null, checked: boolean) {
  return position !== null && position >= 0.5 === checked;
}

export async function mountChoice(
  canvas: HTMLCanvasElement,
  kind: "switch" | "checkbox",
  signal: AbortSignal,
) {
  const runtime = await getGlassRuntime();
  const host = canvas.parentElement;
  if (!host || signal.aborted) return;
  const toggle = kind === "switch";
  const { width, height, margin, top, bottom, unit } = toggle ? SWITCH : CHECKBOX;
  const x = margin * unit,
    y = top * unit,
    w = width * unit,
    h = height * unit;
  const checked = () => host.getAttribute("aria-checked") === "true";
  const fill = { x: Number(checked()), v: 0 };
  const press = { x: 0, v: 0 };
  let drag: { pointer: number; start: number; position: number | null } | undefined;
  let alive = true;
  const spec: GlassViewSpec = {
    width: w + 2 * x,
    height: h + y + bottom * unit,
    unit,
    cursorLight: true,
    contextChange(next) {
      alive = next;
      if (!next) {
        canvas.removeAttribute("data-painted");
        canvas.getContext("2d")?.clearRect(0, 0, canvas.width, canvas.height);
      }
    },
    step(dt) {
      const target = drag?.position ?? Number(checked());
      const travelling = toggle && Math.abs(fill.x - target) > 0.08;
      const moving = stepSpring(fill, target, drag ? 40 : 16, toggle && !drag ? 0.76 : 1, dt);
      const pressing = stepSpring(
        press,
        Number(travelling || !!drag || host.matches(":active")),
        PRESS.omega,
        PRESS.zeta,
        dt,
      );
      return moving || pressing;
    },
    draw(bg, _, tokens) {
      if (alive && !canvas.hasAttribute("data-painted")) canvas.dataset.painted = "";
      const amount = saturate(fill.x);
      if (toggle) {
        drawTrack(bg, {
          x,
          y: y + h / 2,
          length: w,
          height: h,
          fillEnd: x + w,
          track: tokens.track,
          accent: tokens.accent,
          fillOpacity: amount,
        });
        const knob = { w: 81, h: 51 };
        const lens = pressedLens(press.x, knob, { w: knob.w * 1.55, h: knob.h * 1.55 }, 1, {
          ...scaleOptics(sliderOptics, (knob.h * 1.55) / 120),
          refraction: 26,
          cornerRadius: 999,
        });
        return {
          ...lens,
          x: margin + 45 + fill.x * 47,
          y: top + height / 2,
          stretchX: 1,
          stretchY: 1,
          shiftX: 0,
          frostCenter: "#fff",
          frostEdge: "#e9ebef",
        };
      }
      roundRect(bg, x, y, w, h, w * 0.3);
      bg.fillStyle = tokens.track;
      bg.fill();
      if (amount > 0) {
        bg.save();
        bg.globalAlpha = amount;
        bg.fillStyle = tokens.accent;
        bg.fill();
        bg.strokeStyle = "#fff";
        bg.lineWidth = w * 0.13;
        bg.lineCap = bg.lineJoin = "round";
        bg.setLineDash([w * 0.85, w * 0.85]);
        bg.lineDashOffset = w * 0.85 * (1 - amount);
        bg.beginPath();
        bg.moveTo(x + w * 0.23, y + h * 0.52);
        bg.lineTo(x + w * 0.42, y + h * 0.7);
        bg.lineTo(x + w * 0.79, y + h * 0.3);
        bg.stroke();
        bg.restore();
      }
      const optics = scaleOptics(sliderOptics, 1.18);
      const lens = pressedLens(press.x, { w: 120, h: 120 }, { w: 142, h: 142 }, 0, {
        ...optics,
        restRefraction: optics.refraction * 0.55,
      });
      return {
        ...lens,
        x: margin + 50,
        y: top + 50,
        radius: lens.hy * 0.6,
        stretchX: 1,
        stretchY: 1,
        shiftX: 0,
      };
    },
  };
  const view = await runtime.createView(canvas, () => spec);
  if (signal.aborted) return view;
  Object.assign(canvas.style, {
    width: spec.width + "px",
    height: spec.height + "px",
    left: "calc(50% - " + spec.width / 2 + "px)",
    top: "calc(50% - " + (y + h / 2) + "px)",
  });
  // 只在拖动时追随指针，点击和键盘继续由 Base UI 提交。拖回原侧不应切换。
  let cancelClick = false;
  host.addEventListener(
    "pointerdown",
    (event) => {
      if (event.button !== 0 || !event.isPrimary || host.hasAttribute("data-disabled")) return;
      cancelClick = false;
      if (toggle) {
        host.setPointerCapture(event.pointerId);
        drag = { pointer: event.pointerId, start: event.clientX, position: null };
      }
      view.invalidate();
    },
    { signal },
  );
  host.addEventListener(
    "pointermove",
    (event) => {
      if (!drag || drag.pointer !== event.pointerId) return;
      const dx = event.clientX - drag.start;
      if (drag.position === null && Math.abs(dx) < 3) return;
      drag.position = saturate(Number(checked()) + dx / (47 * unit));
      view.invalidate();
    },
    { signal },
  );
  host.addEventListener(
    "pointerup",
    (event) => {
      if (drag && drag.pointer === event.pointerId) {
        cancelClick = cancelsClick(drag.position, checked());
        drag = undefined;
      }
      view.invalidate();
    },
    { signal },
  );
  host.addEventListener(
    "lostpointercapture",
    () => {
      drag = undefined;
      view.invalidate();
    },
    { signal },
  );
  host.addEventListener(
    "click",
    (event) => {
      if (cancelClick && event.detail > 0) {
        event.preventDefault();
        event.stopPropagation();
      }
      cancelClick = false;
    },
    { signal, capture: true },
  );
  return view;
}
