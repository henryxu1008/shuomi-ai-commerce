import {describe,expect,it} from "vitest";
import {galleryAnchorAt,galleryArrowTip} from "./chat-gallery-arrow-placement";

describe("benefit arrows follow the rendered photo frame",()=>{
  it("maps a landscape preview point back to the matching exported arrow tip",()=>{
    const frame={x:42,y:302,width:940,height:626};
    const anchor=galleryAnchorAt(frame,{x:343,y:480});
    expect(anchor).toEqual({x:320,y:284});
    expect(galleryArrowTip(frame,anchor!)).toEqual({x:342,y:479});
    expect(galleryAnchorAt(frame,{x:500,y:240})).toBeUndefined();
  });
  it("ignores portrait side gutters and clamps photo-edge taps to the existing anchor range",()=>{
    const frame={x:268,y:250,width:487,height:731};
    expect(galleryAnchorAt(frame,{x:159,y:500})).toBeUndefined();
    expect(galleryAnchorAt(frame,{x:800,y:500})).toBeUndefined();
    expect(galleryAnchorAt(frame,{x:755,y:500})).toBeUndefined();
    expect(galleryAnchorAt(frame,{x:512,y:981})).toBeUndefined();
    expect(galleryAnchorAt(frame,{x:512,y:249})).toBeUndefined();
    expect(galleryAnchorAt(frame,{x:268,y:250})).toEqual({x:50,y:50});
    expect(galleryAnchorAt(frame,{x:754.999,y:980.999})).toEqual({x:950,y:950});
    expect(galleryAnchorAt(frame,{x:269,y:980})).toEqual({x:50,y:950});
    expect(galleryAnchorAt(frame,{x:512,y:616})).toEqual({x:501,y:501});
  });
});
