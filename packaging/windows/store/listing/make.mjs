// Draws store-poster-1440x2160.png and store-box-2160x2160.png beside this file
// from the program's own icon and font. Needs playwright-core and Chrome:
//   PLAYWRIGHT_AT=/path/to/node_modules/ node packaging/windows/store/listing/make.mjs
// OUT names another folder for the pictures.
import {createRequire} from 'module';import fs from 'fs';import {fileURLToPath} from 'url';
const r=createRequire(process.env.PLAYWRIGHT_AT||import.meta.url);const {chromium}=r('playwright-core');
const d=fileURLToPath(new URL('.',import.meta.url)),top=fileURLToPath(new URL('../../../../',import.meta.url));const svg=fs.readFileSync(top+'assets/icon/pn-scripts-assistant.svg','utf8').replace(/^[\s\S]*?<svg/,'<svg');const font=fs.readFileSync(top+'clients/internal/fonts/manrope.woff2').toString('base64');
const b=await chromium.launch({executablePath:'/usr/bin/google-chrome',args:['--mute-audio','--disable-speech-api']});
let s=7;const rnd=()=>(s=(s*16807)%2147483647)/2147483647;
for(const [n,w,h,icon,fs1] of [['poster-1440x2160',720,1080,430,76],['box-2160x2160',1080,1080,520,92]]){
 let dots='';for(let i=0;i<46;i++)dots+=`<circle cx="${rnd()*w}" cy="${rnd()*h}" r="${.7+rnd()*1.6}" fill="#8ff0e0" opacity="${.15+rnd()*.5}"/>`;
 let rings='';for(const k of [.62,.86,1.12,1.4])rings+=`<circle cx="${w/2}" cy="${h*.42}" r="${icon*k}" fill="none" stroke="#5eead4" stroke-opacity=".1"/>`;
 const p=await b.newPage({viewport:{width:w,height:h},deviceScaleFactor:n[0]==='p'?2:2});
 await p.setContent(`<style>@font-face{font-family:M;src:url(data:font/woff2;base64,${font});font-weight:200 800}*{margin:0}body{width:${w}px;height:${h}px;background:radial-gradient(circle at 50% 42%,#17383b 0,#0c1b22 42%,#060b12 88%);font-family:M;position:relative;overflow:hidden}svg.bg{position:absolute;inset:0}.i{position:absolute;left:${(w-icon)/2}px;top:${h*.42-icon/2}px;width:${icon}px;height:${icon}px}.i svg{width:100%;height:100%}h1{position:absolute;left:0;right:0;top:${h*.42+icon/2+h*.055}px;text-align:center;color:#eafffb;font-weight:700;font-size:${fs1}px;line-height:1.12;letter-spacing:-.02em}</style><svg class="bg" width="${w}" height="${h}">${rings}${dots}</svg><div class="i">${svg}</div><h1>PN Scripts${w<h?'<br>':' '}Assistant</h1>`);
 await p.evaluate(()=>document.fonts.ready);await p.waitForTimeout(400);await p.screenshot({path:`${process.env.OUT||d}/store-${n}.png`});await p.close();}
await b.close();
