import { describe, it } from "vitest";
import { RuleTester } from "eslint";
import rule from "./no-native-title.mjs";

RuleTester.describe = describe;
RuleTester.it = it;

const ruleTester = new RuleTester({
  languageOptions: { parserOptions: { ecmaFeatures: { jsx: true } } },
});

ruleTester.run("no-native-title", rule, {
  valid: [
    { code: '<button aria-label="Copy" />' },
    { code: '<PageHeader title="Sessions" />' },
    { code: "<Dialog.Root title={name} />" },
    { code: "<svg><title>Logo</title></svg>" },
  ],
  invalid: [
    {
      code: '<button title="Copy" />',
      errors: [{ messageId: "useTooltip", data: { tag: "button" } }],
    },
    { code: "<span title={name} />", errors: [{ messageId: "useTooltip", data: { tag: "span" } }] },
  ],
});
