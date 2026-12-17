import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { TitleReviewControls, TitleReviewDetail } from "./title-review-detail";
import { contentProposalFixture } from "@/test/product-content-review-fixture";
import { parseProductTitleProposal } from "@/lib/api/product-title-review";

afterEach(cleanup);
it("identifies the review target and distinguishes captured evidence", () => {
  const p = parseProductTitleProposal(contentProposalFixture())!;
  render(<TitleReviewDetail proposal={p} />);
  expect(screen.getByText(p.input.product_key)).toBeInTheDocument();
  expect(screen.getByText("采集的资料")).toBeInTheDocument();
});
it("presents source and comparison without internal identifiers", () => {
  const f = contentProposalFixture();
  const p = parseProductTitleProposal({ ...f, evidence: [{ id: "evidence-secret", reference_type: "user_input", reference_id: "ref-secret", snapshot_id: "snapshot-secret", checksum: "sha256:secret" }] })!;
  render(<TitleReviewDetail proposal={p} />);
  expect(screen.getByText("用户提供的资料")).toBeInTheDocument();
  expect(screen.getByText("Original description")).toBeInTheDocument();
  expect(screen.getByText("Suggested description")).toBeInTheDocument();
  expect(screen.queryByText(/evidence-secret|ref-secret|snapshot-secret|sha256:secret|product-content-review-v1/)).not.toBeInTheDocument();
});
it("compares all selected text fields and sends an edit of the whole frozen set", () => {
  const p = parseProductTitleProposal(contentProposalFixture())!;
  const decide = vi.fn();
  render(<><TitleReviewDetail proposal={p} /><TitleReviewControls proposal={p} permissions={["listingkit.admin.write"]} roles={[]} userId="owner" pending={false} decide={decide} apply={vi.fn()} /></>);
  expect(screen.getByText("Original description")).toBeInTheDocument();
  expect(screen.getByText("Suggested description")).toBeInTheDocument();
  expect(screen.getByText("ja · 标题、描述")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "编辑内容" }));
  fireEvent.change(screen.getByLabelText("编辑描述"), { target: { value: "Reviewed description" } });
  fireEvent.click(screen.getByRole("button", { name: "保存为待审核提案" }));
  expect(decide).toHaveBeenCalledWith("edit", undefined, [{ field: "title", value: "Suggested title" }, { field: "description", value: "Reviewed description" }]);
});
it.each(["read_only", "unavailable"])("keeps content %s suggestions readable without adoption controls", mode => {
  const f = contentProposalFixture();
  const p = parseProductTitleProposal({ ...f, execution_mode: mode === "unavailable" ? undefined : { ...f.execution_mode, mode } })!;
  render(<TitleReviewControls proposal={p} roles={[]} permissions={["listingkit.admin.write", "local_agent.write"]} userId="owner" pending={false} decide={vi.fn()} apply={vi.fn()} />);
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.getByText(mode === "read_only" ? /本次为只读权限/ : /无法读取本次冻结权限/)).toBeInTheDocument();
});

it("limits an edit to the selected selling point and compares the original positions",()=>{
  const f=contentProposalFixture();
  const selection={...f.content.selection,sellingPoints:true};
  const values=(points:string[])=>({field:"selling_points",value:JSON.stringify(points)});
  const after=[...f.content.after,values(["Keep me","Revise me"])];
  const p=parseProductTitleProposal({...f,execution:{...f.execution,ContentSelection:selection},
    content:{...f.content,selection,before:[...f.content.before,values(["Keep me","Old"])],after}})!;
  const decide=vi.fn();
  render(<><TitleReviewDetail proposal={p}/><TitleReviewControls proposal={p} permissions={["listingkit.admin.write"]} roles={[]} userId="owner" pending={false} decide={decide} apply={vi.fn()}/></>);
  expect(screen.getByText("第 1 条 · 未变")).toBeVisible();
  expect(screen.getByText("第 2 条 · 已修改")).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"编辑内容"}));
  fireEvent.change(screen.getByLabelText("修改范围"),{target:{value:"point-2"}});
  expect(screen.getAllByRole("textbox")).toHaveLength(1);
  fireEvent.change(screen.getByLabelText("编辑第 2 条卖点"),{target:{value:"New second"}});
  expect(screen.getByText("New second",{selector:"p"})).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
  expect(decide).toHaveBeenCalledWith("edit",undefined,[...f.content.after,values(["Keep me","New second"])]);
});

it("keeps the frozen point locked across edits and refuses inconsistent review data",()=>{
  const f=contentProposalFixture();
  const selection={targetLanguage:"de-DE",sellingPoints:true};
  const before=[{field:"selling_points",value:'["A & B","Vorher"]'}];
  const after=[{field:"selling_points",value:'["A & B","Neu"]'}];
  const review={...f,selling_point_position:2,
    execution:{...f.execution,ContentSelection:selection,binding:{...f.execution.binding,ContextKind:"own_product"}},
    content:{...f.content,selection,before,after}};
  const proposal=parseProductTitleProposal(review)!;
  expect(proposal).toBeTruthy();
  expect(parseProductTitleProposal({...review,selling_point_position:1})).toBeFalsy();
  expect(parseProductTitleProposal({...review,selling_point_position:3})).toBeFalsy();
  const decide=vi.fn();
  render(<TitleReviewControls proposal={proposal} permissions={["listingkit.admin.write"]} roles={[]} userId="owner" pending={false} decide={decide} apply={vi.fn()}/>);
  fireEvent.click(screen.getByRole("button",{name:"编辑内容"}));
  expect(screen.queryByLabelText("修改范围")).toBeNull();
  expect(screen.getAllByRole("textbox")).toHaveLength(1);
  fireEvent.change(screen.getByLabelText("编辑第 2 条卖点"),{target:{value:"Geprüft"}});
  fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
  expect(decide).toHaveBeenCalledWith("edit",undefined,[{field:"selling_points",value:'["A & B","Geprüft"]'}]);
});

it("distinguishes a new description from a revised title",()=>{
  const f=contentProposalFixture();
  f.content.before[1].value="";
  const p=parseProductTitleProposal(f)!;
  render(<TitleReviewDetail proposal={p}/>);
  expect(screen.getByText("标题 · 已修改")).toBeVisible();
  expect(screen.getByText("描述 · 新增")).toBeVisible();
});

it.each(["product","edit","unchanged","locked","duplicate","empty"])("previews a scoped previous value without saving it (%s)",scenario=>{
  const f=contentProposalFixture();
  const locked=scenario==="locked";
  const selection=locked?{targetLanguage:"en-US",sellingPoints:true}:{...f.content.selection,sellingPoints:true};
  const list=(points:string[])=>({field:"selling_points",value:JSON.stringify(points)});
  const before=[...(locked?[]:f.content.before),list(scenario==="empty"?[]:["Old first",scenario==="duplicate"?"Keep":scenario==="unchanged"?"Now":"Original second"])];
  const after=[...(locked?[]:f.content.after),list(["Keep","Now"])];
  if(locked)before[0]=list(["Keep","Original second"]);
  const prior=[...f.content.after,list(["Other first","Previous edit"])];
  const p=parseProductTitleProposal({...f,...(locked?{selling_point_position:2}:{}),
    execution:{...f.execution,ContentSelection:selection,binding:{...f.execution.binding,ContextKind:"own_product"}},
    content:{...f.content,selection,before,after,decisions:scenario==="edit"?[
      {action:"edit",revision:2,actor:"owner",before:prior,after,at:"2026-12-15T00:00:00Z"},
      {action:"accept",revision:3,actor:"owner",before:after,after,at:"2026-12-15T00:00:00Z"}]:[]}})!;
  const decide=vi.fn();
  render(<TitleReviewControls proposal={p} permissions={["listingkit.admin.write"]} roles={[]} userId="owner" pending={false} decide={decide} apply={vi.fn()}/>);
  fireEvent.click(screen.getByRole("button",{name:"编辑内容"}));
  if(!locked)fireEvent.change(screen.getByLabelText("修改范围"),{target:{value:"point-2"}});
  const restore=screen.queryByRole("button",{name:"填入修改前的商品文字"});
  if(!["edit","product"].includes(scenario)){
    expect(restore).toBeNull();
    expect(decide).not.toHaveBeenCalled();
    return;
  }
  fireEvent.click(scenario==="edit"?screen.getByRole("button",{name:"填入上次编辑前的建议"}):restore!);
  const expected=scenario==="edit"?"Previous edit":"Original second";
  expect(screen.getByLabelText("编辑第 2 条卖点")).toHaveValue(expected);
  expect(screen.getByText(expected,{selector:"p"})).toBeVisible();
  expect(screen.getByRole("button",{name:"填入修改前的商品文字"})).toBeDisabled();
  expect(decide).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
  expect(decide).toHaveBeenCalledWith("edit",undefined,[...f.content.after,list(["Keep",expected])]);
});

it.each(["title","all","single change","last edit","same list"])("never offers an unchanged product as a previous draft (%s)",scenario=>{
  const f=contentProposalFixture();
  const simple=scenario==="title",list=scenario==="same list";
  const selection=simple?{targetLanguage:"ja",title:true}:list?{targetLanguage:"ja",sellingPoints:true}:f.content.selection;
  const before=list?[{field:"selling_points",value:'["A \\u0026 B","Original"]'}]:f.content.before.slice(0,simple?1:2);
  const after=list?[{field:"selling_points",value:'["A & B","Updated"]'}]:scenario==="single change"?[f.content.after[0],before[1]]:f.content.after.slice(0,before.length);
  const p=parseProductTitleProposal({...f,
    execution:{...f.execution,ContentSelection:selection,binding:{...f.execution.binding,ContextKind:"own_product"}},
    content:{...f.content,selection,before,after,decisions:scenario==="last edit"?[
      {action:"edit",revision:2,actor:"owner",before,after,at:"2026-12-15T00:00:00Z"}]:[]}})!;
  const decide=vi.fn();
  render(<TitleReviewControls proposal={p} permissions={["listingkit.admin.write"]} roles={[]} userId="owner" pending={false} decide={decide} apply={vi.fn()}/>);
  fireEvent.click(screen.getByRole("button",{name:"编辑内容"}));
  if(list||scenario==="single change")fireEvent.change(screen.getByLabelText("修改范围"),{target:{value:list?"point-2":"title"}});
  expect(screen.queryByRole("button",{name:scenario==="last edit"?"填入上次编辑前的建议":"填入修改前的商品文字"})).toBeNull();
  expect(screen.getByRole("button",{name:"保存为待审核提案"})).toBeDisabled();
  expect(decide).not.toHaveBeenCalled();
});

it("edits only frozen copy targets and rejects out-of-scope review history",()=>{
  const f=contentProposalFixture();
  const positions=[1,3];
  const id="20000000-1234-4321-8765-000000000002";
  const points=(items:string[])=>({field:"selling_points",value:JSON.stringify(items)});
  const before=[f.content.before[0],points(["First","Keep","Third"])];
  const after=[f.content.after[0],points(["Old first","Keep","Old third"])];
  const selection={title:true,sellingPoints:true,targetLanguage:"ja"};
  const restored_from={proposal_id:id,task_id:id,assistant_message_id:id,conversation_id:id,
    revision:"2",product_version:f.input.base_version,publication_id:"adopted",targets:{title:true,positions}};
  const data={...f,execution:undefined,execution_mode:undefined,restored_from,content:{...f.content,selection,before,after}};
  const p=parseProductTitleProposal(data);
  expect(p).not.toBeNull();
  expect(parseProductTitleProposal({...data,content:{...data.content,before:before.slice(0,1)}})).toBeNull();
  const outside=[after[0],points(["Old first","Overwritten","Old third"])];
  expect(parseProductTitleProposal({...data,content:{...data.content,after:outside}})).toBeNull();
  expect(parseProductTitleProposal({...data,content:{...data.content,decisions:[{action:"edit",revision:2,actor:"owner",at:"2026-01-01T00:00:00Z",before:outside,after}]}})).toBeNull();
  expect(parseProductTitleProposal({...data,restored_from:{...restored_from,targets:{positions}}})).toBeNull();
  const decide=vi.fn();
  render(<TitleReviewControls proposal={p!} roles={[]} permissions={["listingkit.admin.write"]} userId="owner" pending={false} decide={decide} apply={vi.fn()} />);
  fireEvent.click(screen.getByRole("button",{name:"编辑内容"}));
  expect(screen.queryByLabelText("修改范围")).toBeNull();
  expect(screen.queryByLabelText("编辑第 2 条卖点")).toBeNull();
  expect(screen.getByLabelText("编辑第 1 条卖点")).toHaveValue("Old first");
  fireEvent.change(screen.getByLabelText("编辑标题"),{target:{value:"Edited title"}});
  fireEvent.change(screen.getByLabelText("编辑第 3 条卖点"),{target:{value:"Edited third"}});
  fireEvent.click(screen.getByRole("button",{name:"保存为待审核提案"}));
  expect(decide).toHaveBeenCalledWith("edit",undefined,[{field:"title",value:"Edited title"},points(["Old first","Keep","Edited third"])]);
});

it.each([["pending", "Two  compartments"], ["accepted", "Two  compartments"], ["pending", "<p><strong>Two compartments</strong></p>"]])("never offers adoption of a %s pair with unchanged description: %s", (state, repeated) => {
  const f = contentProposalFixture();
  const selection = {targetLanguage:"en-US", description:true, sellingPoints:true};
  const proposal = parseProductTitleProposal({...f, state,
    execution:{...f.execution, ContentSelection:selection,binding:{...f.execution.binding,ContextKind:"own_product"}},
    content:{...f.content,selection,
      before:[{field:"description",value:"Two compartments"},{field:"selling_points",value:"[]"}],
      after:[{field:"description",value:repeated},{field:"selling_points",value:'["Raised edges","Ink or Sand","Two compartments"]'}]}
  })!;
  const decide=vi.fn(),apply=vi.fn();
  render(<><TitleReviewDetail proposal={proposal}/><TitleReviewControls proposal={proposal} permissions={["listingkit.admin.write"]} roles={[]} userId="owner" pending={false} decide={decide} apply={apply}/></>);
  expect(screen.getByText(/描述未改写/)).toBeVisible();
  expect(screen.getByRole("heading",{name:"描述 · 未改写"})).toBeVisible();
  expect(screen.queryByRole("button",{name:/接受提案|应用到标准商品/})).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button",{name:"编辑内容"}));
  expect(screen.getByLabelText("编辑描述")).toBeVisible();
  expect(decide).not.toHaveBeenCalled();
  expect(apply).not.toHaveBeenCalled();
});
