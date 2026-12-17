// Deterministic synthetic PNG. No provider/image/asset dependency and no
// zlib implementation-dependent compression: one uncompressed DEFLATE block.
function u32(value){
 const b=Buffer.alloc(4);b.writeUInt32BE(value>>>0);return b;
}
function crc32(bytes){
 let n=0xffffffff;
 for(const byte of bytes){n^=byte;for(let i=0;i<8;i++)n=(n>>>1)^((n&1)?0xedb88320:0);}
 return (n^0xffffffff)>>>0;
}
function chunk(type,body){
 const typed=Buffer.concat([Buffer.from(type,"ascii"),body]);
 return Buffer.concat([u32(body.length),typed,u32(crc32(typed))]);
}
export function makeSyntheticPODImage(){
 const size=48;
 const raw=Buffer.alloc(size*(1+size*4));
 for(let y=0;y<size;y++)for(let x=0;x<size;x++){
  const i=y*(1+size*4)+1+4*x;
  const tee=(y>=11&&y<21&&x>=8&&x<40||y>=11&&y<39&&x>=15&&x<33)&&!(y<16&&x>=21&&x<27);
  const color=tee?[26,82,100,255]:[238,236,227,255];
  for(let c=0;c<4;c++)raw[i+c]=color[c];
 }
 let a=1,b=0;
 for(const v of raw){a=(a+v)%65521;b=(b+a)%65521}
 const n=raw.length,l=Buffer.from([1,n&255,n>>>8,(~n)&255,((~n)>>>8)&255]);
 const z=Buffer.concat([Buffer.from([0x78,0x01]),l,raw,u32((b<<16)|a)]);
 const ihdr=Buffer.concat([u32(size),u32(size),Buffer.from([8,6,0,0,0])]);
 return Buffer.concat([Buffer.from([137,80,78,71,13,10,26,10]),chunk("IHDR",ihdr),chunk("IDAT",z),chunk("IEND",Buffer.alloc(0))]);
}
