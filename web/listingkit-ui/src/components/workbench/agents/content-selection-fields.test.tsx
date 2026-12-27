import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { expect, it } from "vitest";
import type { ContentSelection } from "@/lib/contracts/content-selection";
import { ContentSelectionFields } from "./content-selection-fields";

function Selection() {
  const [value, onChange] = useState<ContentSelection>({ targetLanguage: "en-US" });
  return <ContentSelectionFields value={value} onChange={onChange} />;
}

it("explains which model setting applies as the selected content categories change", () => {
  render(<Selection />);
  const toggle = (name: string) => fireEvent.click(screen.getByRole("checkbox", { name }));
  expect(screen.queryByText(/企业文本模型/)).toBeNull();
  toggle("标题");
  expect(screen.getByText(/仅生成标题.*单项.*商品内容智能体.*企业文本模型/)).toBeTruthy();
  toggle("描述");
  expect(screen.getByText(/2 类.*商品内容智能体.*未指定.*企业文本模型/)).toBeTruthy();
  expect(screen.queryByText(/仅生成标题/)).toBeNull();
  toggle("标题");
  expect(screen.getByText(/仅生成描述.*单项/)).toBeTruthy();
  toggle("描述");
  toggle("卖点");
  expect(screen.getByText(/多条卖点仍算一类.*单项/)).toBeTruthy();
  toggle("SEO关键词");
  fireEvent.change(screen.getByLabelText("目标语言"), { target: { value: "ja" } });
  expect(screen.getByText(/2 类.*商品内容智能体/)).toBeTruthy();
  toggle("卖点");
  expect(screen.getByText(/仅生成SEO关键词.*单项/)).toBeTruthy();
  toggle("SEO关键词");
  expect(screen.queryByText(/企业文本模型/)).toBeNull();
});
