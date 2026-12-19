import {afterEach,expect,it,vi} from "vitest";
import {cleanup,render,screen,within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {PreferencesForm} from "./platform-model-preferences-form";
afterEach(cleanup);
const base={view:{originVersion:"origin1",revision:"r1",settings:{}},busy:false,pending:false,error:"",save:vi.fn().mockResolvedValue(undefined),recover:vi.fn(),refresh:vi.fn(),canStopWaiting:false,stopWaiting:vi.fn(),model:"fixture"};
it("offers all four capabilities on first paint, saves only on explicit click, and resets without writing until saved",async()=>{
 const u=userEvent.setup(); const {rerender}=render(<PreferencesForm {...base}/>);
 expect(screen.getAllByRole("group")).toHaveLength(4);
 expect(screen.getByText("未保存草稿，当前显示自动")).toBeVisible();
 const tools=()=>within(screen.getByRole("group",{name:"工具调用"}));
 expect(tools().getByRole("button",{name:"自动"})).toHaveAttribute("aria-pressed","true");
 await u.click(tools().getByRole("button",{name:"支持"})); expect(base.save).not.toHaveBeenCalled();
 await u.click(screen.getByRole("button",{name:"保存配置"}));expect(base.save).toHaveBeenCalledWith(expect.objectContaining({tools:"allow"}));
 rerender(<PreferencesForm {...base} view={{...base.view,revision:"r2",settings:{tools:"allow"}}}/>);
 await u.click(screen.getByRole("button",{name:"恢复自动"})); expect(base.save).toHaveBeenCalledTimes(1);
 await u.click(screen.getByRole("button",{name:"保存配置"}));expect(base.save).toHaveBeenLastCalledWith({});
});
it("keeps controls visible without an owner, does not fabricate a saved value or enable writes",()=>{
 render(<PreferencesForm {...base} view={undefined} unavailable="此型号没有可保存的独立登记记录。"/>);
 expect(screen.getByText("此型号没有可保存的独立登记记录。")).toBeVisible();
 expect(within(screen.getByRole("group",{name:"视觉输入"})).getByText("自动")).toBeDisabled();
 expect(screen.getByRole("button",{name:"保存配置"})).toBeDisabled();
 expect(screen.queryByText("当前配置已保存")).not.toBeInTheDocument();
});
it("does not describe the initial absent revision as a saved or active configuration",()=>{
 render(<PreferencesForm {...base} view={{...base.view,revision:"NONE"}}/>);
 expect(screen.getByText("未保存草稿，当前显示自动")).toBeVisible();
 expect(screen.queryByText("已保存草稿，未应用到调用")).not.toBeInTheDocument();
});
it("an account-wide newer CAS token is not proof of another model's draft; only per-model values count",()=>{
 const {rerender}=render(<PreferencesForm {...base} view={{...base.view,revision:"other-model-saved",settings:{}}}/>);
 expect(screen.getByText("未保存草稿，当前显示自动")).toBeVisible();
 rerender(<PreferencesForm {...base} view={{...base.view,revision:"other-model-saved",settings:{vision:"allow"}}}/>);
 expect(screen.getByText("已保存草稿，未应用到调用")).toBeVisible();
});