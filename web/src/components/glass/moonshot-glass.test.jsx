import React from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { parse } from "next/dist/compiled/node-html-parser";
import { describe, expect, it, vi } from "vitest";
import LoginPage from "@/app/login/page";
import { AuthProvider } from "@/lib/auth-context";
import { I18nProvider } from "@/lib/i18n";
import { ThemeProvider } from "@/lib/theme";
import { GITHUB_REPO_URL, portalPrimaryCta } from "@/lib/portal";
import { PortalHeader, PortalHero } from "@/components/portal/portal-hero";
import { PortalCta } from "@/components/portal/portal-closing";
import { PortalGetStarted } from "@/components/portal/portal-get-started";
import { CapsuleSwitch } from "@/components/capsule-switch";
import { SegmentedChoice } from "@/components/segmented-choice";
import { MessageJumpButton } from "@/components/shared/message-jump-button";
import { AutoRefreshButton } from "@/components/shared/auto-refresh-button";
import { SaveButton } from "@/components/shared/save-button";
import { TooltipProvider } from "@/components/ui/tooltip";
import { TimeRangePicker } from "@/components/ui/time-range-picker";
import { LanguageSwitcher } from "@/components/language-switcher";
import { ClearableInput } from "./clearable-input";
import { GlassSwitch, GlassCheckbox } from "./choice";
import { ActionButton } from "./action-button";
import { PopupScope, usePopupSurface, usePopupTrigger } from "./popup";

vi.mock("@/components/provider-icon", () => ({ ProviderIcon: () => null }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: () => {}, replace: () => {}, prefetch: () => {} }),
}));
const useGlass = vi.hoisted(() => vi.fn());
vi.mock("./use-moonshot-glass", () => ({ useMoonshotGlass: useGlass }));
const scroll = vi.hoisted(() => ({ active: true }));
vi.mock("@/components/ui/message-scroller", () => ({
  MessageScrollerButton: ({ render, children, direction, behavior }) =>
    render(
      { children, "data-direction": direction, "data-behavior": behavior, inert: !scroll.active },
      { active: scroll.active },
    ),
}));

const glass = {
  GlassPopupAnchor: () => <canvas data-anchor="" />,
  GlassPopupSurface: () => <canvas data-surface="" />,
  GlassCard: (props) => (
    <div data-glass-host="" {...props}>
      <canvas data-card="" />
    </div>
  ),
  GlassLens: ({ value }) => <canvas data-lens={value} />,
  GlassSwap: ({ children }) => children,
  GlassLayer: ({ material, swell = true, pull = true, droplet }) => (
    <canvas
      data-pull={String(pull)}
      data-material={material}
      data-swell={String(swell)}
      data-droplet={droplet}
    />
  ),
};

function render(content) {
  return parse(
    renderToStaticMarkup(
      <I18nProvider>
        <ThemeProvider>{content}</ThemeProvider>
      </I18nProvider>,
    ),
  );
}

describe("登录入口", () => {
  it.each([true, false])("玻璃可用 %s 时增强已开放的登录方式和语言菜单", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const page = render(
      <AuthProvider>
        <LoginPage />
      </AuthProvider>,
    );
    const buttons = page.querySelectorAll("button[aria-busy]");
    expect(buttons.map((button) => button.getAttribute("data-variant"))).toEqual([
      "default",
      "secondary",
    ]);
    expect(page.querySelectorAll("[data-glass-host]")).toHaveLength(enabled ? 3 : 0);
    for (const button of buttons) {
      expect(button.getAttribute("aria-busy")).toBe("false");
      expect(button.querySelector('[data-slot="locale-stable"]')).toBeTruthy();
      expect(button.hasAttribute("data-glass-host")).toBe(enabled);
      if (enabled)
        expect(
          button.querySelector('canvas[data-material="tinted"][data-pull="true"]'),
        ).toBeTruthy();
    }
  });
});

describe("门户玻璃增强", () => {
  it.each([false, true])("玻璃可用 %s 时保持四个步骤的玻璃层与演示窗", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const page = render(<PortalGetStarted />);
    expect(page.querySelectorAll("canvas")).toHaveLength(enabled ? 5 : 0);
    expect(page.querySelectorAll("[data-glass-host]")).toHaveLength(enabled ? 5 : 0);
    if (enabled) {
      const active = page.querySelector('ol button[aria-expanded="true"]');
      expect(active.parentNode.querySelector('canvas[data-swell="false"]')).toBeTruthy();
      const frame = page.querySelector("#portal-step-window");
      expect(frame.querySelector('[aria-hidden="true"] > canvas[data-card]')).toBeTruthy();
      // 右侧示例是卡片的兄弟节点，不能作为背景快照留在下一步。
      expect(frame.hasAttribute("data-glass-skip")).toBe(true);
    }
  });

  it.each([false, true])("页头和首尾操作区增强导航、语言菜单和两处主链接，登录态 %s", (hasUser) => {
    useGlass.mockReturnValue(glass);
    const cta = portalPrimaryCta({ isLoading: false, hasUser });
    const page = render(
      <>
        <PortalHeader cta={cta} />
        <PortalHero cta={cta} />
        <PortalCta cta={cta} />
      </>,
    );
    expect(page.querySelectorAll("[data-glass-host]")).toHaveLength(4);
    expect(
      page.querySelector(
        'header nav[data-glass-host] > canvas[data-material="clear"][data-swell="true"][data-pull="false"]',
      ),
    ).toBeTruthy();
    const links = page.querySelectorAll("section a[data-glass-host]");
    expect(links).toHaveLength(2);
    for (const link of links) {
      expect(link.getAttribute("href")).toBe(cta.href.slice(0, -1));
      expect(link.getAttribute("draggable")).toBe("false");
      expect(link.childNodes[0].getAttribute("data-pull")).toBe("true");
      expect(link.getAttribute("data-variant")).toBe("default");
      expect(link.childNodes[0].getAttribute("data-material")).toBe("tinted");
      expect(link.querySelector('[data-slot="locale-stable"]')).toBeTruthy();
    }
    expect(
      page.querySelectorAll(`section a[href="${GITHUB_REPO_URL}"][rel="noopener noreferrer"]`),
    ).toHaveLength(2);
  });

  it("关闭玻璃时直接输出原有链接", () => {
    useGlass.mockReturnValue(null);
    const cta = portalPrimaryCta({ isLoading: true, hasUser: false });
    const page = render(
      <>
        <PortalHeader cta={cta} />
        <PortalHero cta={cta} />
        <PortalCta cta={cta} />
      </>,
    );
    expect(page.querySelector("[data-glass-host],canvas")).toBeNull();
    expect(page.querySelectorAll(`section a[href="${cta.href.slice(0, -1)}"]`)).toHaveLength(2);
  });
});

describe("控制台分段单选", () => {
  it.each(["7d", "custom"])("日期选择 %s 时日历独立于四个预设", (value) => {
    useGlass.mockReturnValue(glass);
    const page = render(
      <TimeRangePicker value={value} customStart="" customEnd="" onChange={vi.fn()} />,
    );
    const group = page.querySelector('[role="radiogroup"]');
    expect(group?.querySelectorAll('[role="radio"]')).toHaveLength(4);
    expect(group.querySelectorAll('[aria-checked="true"]')).toHaveLength(
      value === "custom" ? 0 : 1,
    );
    expect(group.querySelector("[aria-haspopup]")).toBeNull();
    expect(page.querySelector('[aria-haspopup="dialog"]').getAttribute("aria-pressed")).toBe(
      String(value === "custom"),
    );
  });
  it("语言切换增强原菜单按钮", () => {
    useGlass.mockReturnValue(glass);
    expect(
      render(<LanguageSwitcher />).querySelector(
        'button[aria-haspopup="menu"] > canvas[data-anchor]',
      ),
    ).toBeTruthy();
  });
  const options = [
    { value: "grouped", label: "Grouped" },
    { value: "flat", label: "Flat" },
  ];

  it.each([false, true])("玻璃启用 %s 时保留组名与单选语义", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const page = render(
      <SegmentedChoice
        label="Upstream view"
        value="flat"
        options={options}
        onValueChange={() => {}}
      />,
    );
    const group = page.querySelector('[role="radiogroup"][aria-label="Upstream view"]');
    expect(group.getAttribute("data-variant")).toBe("segmented");
    const radios = group.querySelectorAll('[role="radio"]');
    expect(radios.map((el) => el.getAttribute("aria-checked"))).toEqual(["false", "true"]);
    expect(group.querySelector("[aria-pressed]")).toBeNull();
    expect(group.querySelectorAll("[data-glass-highlight]")).toHaveLength(enabled ? 1 : 0);
    expect(group.querySelectorAll("canvas")).toHaveLength(enabled ? 1 : 0);
    if (enabled) {
      expect(group.querySelector('canvas[data-lens="flat"]')).toBeTruthy();
      expect(radios[1].querySelector("[data-glass-highlight]")).toBeTruthy();
    } else {
      expect(group.querySelector("[data-pressed]")).toBe(radios[1]);
      expect(page.querySelector("[data-glass-host]")).toBeNull();
    }
  });

  it("窄屏用缩写时保留本地化的完整读屏名称", () => {
    useGlass.mockReturnValue(null);
    const page = render(
      <SegmentedChoice
        label="监控时间范围"
        value="15m"
        options={[{ value: "15m", label: "最近 15 分钟", shortLabel: "15m" }]}
        onValueChange={() => {}}
      />,
    );
    const radio = page.querySelector('[role="radio"]');
    expect(radio.getAttribute("aria-label")).toBe("最近 15 分钟");
    expect(radio.text).toContain("15m");
    const spans = radio.querySelectorAll("span");
    expect(spans[0].classNames).toContain("max-sm:hidden");
    expect(spans[1].classNames).toContain("sm:hidden");
  });

  it("紧凑面板保持 24px 的选项高度以及调用方给出的选项顺序", () => {
    useGlass.mockReturnValue(glass);
    const page = render(
      <SegmentedChoice
        label="排行维度"
        value="apikey"
        size="compact"
        options={["model", "apikey", "harness"].map((value) => ({ value, label: value }))}
        onValueChange={() => {}}
      />,
    );
    const radios = page.querySelectorAll('[role="radio"]');
    expect(radios.map((el) => el.text)).toEqual(["model", "apikey", "harness"]);
    for (const radio of radios) expect(radio.classNames).toContain("h-6");
  });
});

describe("刷新组合", () => {
  it.each([true, false])("玻璃可用 %s 时保留独立的刷新与频率按钮", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const page = render(
      <AutoRefreshButton
        intervalMs={5000}
        cycle={2}
        fetching
        options={[5000, 10000]}
        onRefresh={() => {}}
        onIntervalChange={() => {}}
      />,
    );
    const group = page.querySelector('[role="group"]');
    expect(group.hasAttribute("data-glass-host")).toBe(enabled);
    expect(group.querySelectorAll("canvas")).toHaveLength(enabled ? 2 : 0);
    if (enabled) {
      expect(group.querySelector('canvas[data-swell="false"]')).toBeTruthy();
      expect(
        group.querySelector('button[aria-haspopup="menu"] > canvas[data-anchor]'),
      ).toBeTruthy();
    }
    const buttons = group.querySelectorAll("button");
    expect(buttons).toHaveLength(2);
    expect(buttons[0].getAttribute("aria-label")).toContain("5s");
    expect(buttons[0].hasAttribute("data-fetching")).toBe(true);
    expect(buttons[0].querySelector(".refresh-ring").getAttribute("style")).toContain("5000ms");
    expect(buttons[1].getAttribute("aria-haspopup")).toBe("menu");
    expect(buttons[1].getAttribute("aria-label")).toBeTruthy();
  });
});

describe("玻璃表单", () => {
  it.each([true, false])("玻璃可用 %s 时保留同一受控输入框，空值不提供清空操作", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const field = (value) =>
      render(<ClearableInput id="profile-name" value={value} onValueChange={vi.fn()} />);
    const page = field("小月");
    expect(page.querySelector("input#profile-name").getAttribute("value")).toBe("小月");
    expect(page.querySelectorAll("button[data-glass-drop]")).toHaveLength(enabled ? 1 : 0);
    if (enabled) {
      expect(page.querySelector('canvas[data-droplet="apart"]')).toBeTruthy();
      expect(field("").querySelector("button[data-glass-drop]").getAttribute("tabindex")).toBe(
        "-1",
      );
      expect(field("").querySelector('canvas[data-droplet="merged"]')).toBeTruthy();
    }
  });
  it("玻璃可用时清空键常驻右内边距并带焦点轮廓", () => {
    useGlass.mockReturnValue(glass);
    const page = render(<ClearableInput id="profile-name" value="" onValueChange={vi.fn()} />);
    const classes = (element) => element.getAttribute("class")?.split(/\s+/) ?? [];
    expect(classes(page.querySelector("input#profile-name"))).toContain("pr-14");
    expect(classes(page.querySelector("button[data-glass-drop]"))).toEqual(
      expect.arrayContaining([
        "focus-visible:outline-2",
        "focus-visible:outline-offset-2",
        "focus-visible:outline-ring",
      ]),
    );
  });
  it.each([true, false])("玻璃可用 %s 时保持核心任务锁和模块开关语义", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const page = render(
      <>
        <GlassSwitch aria-label="核心" checked disabled />
        <GlassCheckbox id="demo" checked={false} onCheckedChange={vi.fn()} />
      </>,
    );
    expect(page.querySelector('[role="switch"][aria-checked="true"][data-disabled]')).toBeTruthy();
    expect(page.querySelector('[role="checkbox"][aria-checked="false"]')).toBeTruthy();
    expect(page.querySelector("#demo")).toBeTruthy();
    expect(page.querySelectorAll("canvas[data-glass-control]")).toHaveLength(enabled ? 2 : 0);
    if (enabled) {
      for (const canvas of page.querySelectorAll("canvas[data-glass-control]")) {
        expect(canvas.getAttribute("class")?.split(/\s+/)).toContain("size-0");
      }
    }
  });
  it("请求时合并水滴、锁定提交，成功后仍能播放反馈", () => {
    useGlass.mockReturnValue(glass);
    const labels = { idle: "创建", pending: "创建中", saved: "已创建", error: "重试" };
    const button = (status) =>
      render(<ActionButton labels={labels} status={status} onClick={vi.fn()} />).querySelector(
        "button",
      );
    expect(button("pending").hasAttribute("disabled")).toBe(true);
    expect(button("pending").querySelector('[data-droplet="merged"]')).toBeTruthy();
    expect(button("saved").getAttribute("aria-disabled")).toBe("true");
    expect(button("error").hasAttribute("disabled")).toBe(false);
  });
  it("成功反馈时仍遵从调用方的禁用状态", () => {
    useGlass.mockReturnValue(glass);
    const labels = { idle: "创建", pending: "创建中", saved: "已创建", error: "重试" };
    const button = render(
      <ActionButton labels={labels} status="saved" disabled onClick={vi.fn()} />,
    ).querySelector("button");
    expect(button.hasAttribute("disabled")).toBe(true);
  });
});

describe("玻璃弹层未增强时的 DOM 兼容", () => {
  function PopupProbe() {
    const triggerProps = { children: "创建" };
    const trigger = usePopupTrigger(triggerProps.children);
    const surfaceProps = { children: <span data-content="">内容</span> };
    const surface = usePopupSurface(surfaceProps.children);
    return (
      <>
        <button data-trigger="" {...triggerProps} {...trigger} />
        <div data-surface="" {...surfaceProps} {...surface.props} />
      </>
    );
  }

  it("玻璃不可用时保留触发器与表面原有子节点", () => {
    useGlass.mockReturnValue(null);
    const page = render(
      <PopupScope opening="stretch">
        <PopupProbe />
      </PopupScope>,
    );
    const trigger = page.querySelector("button[data-trigger]");
    expect(trigger.text).toBe("创建");
    expect(trigger.querySelector("[data-slot='locale-stable'], [data-glass-host]")).toBeNull();
    expect(trigger.hasAttribute("data-glass-host")).toBe(false);
    const surface = page.querySelector("[data-surface]");
    expect(surface.querySelector("[data-glass-list]")).toBeNull();
    expect(surface.hasAttribute("data-glass-popup")).toBe(false);
    expect(surface.hasAttribute("data-glass-skip")).toBe(false);
    expect(surface.querySelector("[data-content]").text).toBe("内容");
  });
});

describe("保存按钮", () => {
  it.each([true, false])("玻璃可用 %s 时只有一个操作入口，未编辑的资料不可提交", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const page = render(
      <SaveButton
        value="Alice"
        label="保存"
        successMessage="资料已更新"
        errorTitle="更新资料失败"
        onSave={vi.fn()}
        disabled
      />,
    );
    const buttons = page.querySelectorAll("button");
    expect(buttons).toHaveLength(1);
    const button = buttons[0];
    expect(button.hasAttribute("disabled")).toBe(true);
    expect(button.getAttribute("aria-busy")).toBe("false");
    expect(button.querySelector('[data-slot="locale-stable"]')).toBeTruthy();
    expect(button.hasAttribute("data-glass-host")).toBe(enabled);
    expect(button.querySelectorAll("canvas")).toHaveLength(enabled ? 1 : 0);
    if (enabled) {
      expect(
        button.querySelector(
          'canvas[data-material="tinted"][data-droplet="apart"][data-pull="true"]',
        ),
      ).toBeTruthy();
      expect(button.querySelector("[data-glass-drop]").getAttribute("aria-hidden")).toBe("true");
    }
  });
});

describe("消息跳转按钮", () => {
  it.each([false, true])("滚动器可跳转 %s 时保留方向、读屏标签和瞬时跳转", (active) => {
    scroll.active = active;
    useGlass.mockImplementation((visible = true) => (visible ? glass : null));
    const page = render(
      <MessageJumpButton direction="start" behavior="instant" label="回到开头" />,
    );
    const button = page.querySelector('button[data-direction="start"][data-behavior="instant"]');
    expect(button.hasAttribute("inert")).toBe(!active);
    expect(button.querySelector(".sr-only").text).toBe("回到开头");
    expect(button.hasAttribute("data-glass-host")).toBe(active);
    expect(button.querySelectorAll("canvas")).toHaveLength(active ? 1 : 0);
    if (active) {
      expect(button.querySelector('canvas[data-swell="true"][data-pull="false"]')).toBeTruthy();
    }
  });

  it("Playground 保留滚动器的默认滚动方式，降级后仍可跳到最新消息", () => {
    scroll.active = true;
    useGlass.mockReturnValue(null);
    const page = render(<MessageJumpButton label="最新消息" />);
    const button = page.querySelector('button[data-direction="end"]');
    expect(button.querySelector(".sr-only").text).toBe("最新消息");
    expect(button.hasAttribute("data-behavior")).toBe(false);
    expect(page.querySelector("canvas,[data-glass-host]")).toBeNull();
  });
});

describe("账户偏好单选组", () => {
  it.each([true, false])("透镜可用 %s 时只有一个滑块且保留焦点顺序", (enabled) => {
    useGlass.mockReturnValue(enabled ? glass : null);
    const options = ["en", "zh", "ja"].map((value) => ({ value, label: value, content: value }));
    const page = render(
      <TooltipProvider>
        <CapsuleSwitch label="语言" value="zh" options={options} onChange={() => {}} />
      </TooltipProvider>,
    );
    const group = page.querySelector('[role="radiogroup"][aria-label="语言"]');
    expect(group.getAttribute("data-variant")).toBe("segmented");
    const radios = group.querySelectorAll('[role="radio"]');
    expect(radios.map((el) => el.getAttribute("tabindex"))).toEqual(["-1", "0", "-1"]);
    expect(radios.map((el) => el.getAttribute("aria-checked"))).toEqual(["false", "true", "false"]);
    expect(group.querySelectorAll(".capsule-thumb")).toHaveLength(enabled ? 0 : 1);
    expect(group.querySelectorAll("[data-glass-highlight]")).toHaveLength(enabled ? 1 : 0);
    if (enabled) {
      expect(group.querySelector('canvas[data-lens="zh"]')).toBeTruthy();
      expect(radios[1].querySelector("[data-glass-highlight]")).toBeTruthy();
    }
  });
});
