const load = require('./infer.cjs');
const fs = require('node:fs');
const {PNG} = require('pngjs');
async function main() {
 const predict=await load();
 const times=[];
 for(const file of fs.readdirSync('samples').filter(f=>f.endsWith('.png')).sort()){
 const {width,height,data}=PNG.sync.read(fs.readFileSync('samples/'+file));
 const rgb=new Uint8Array(width*height*3);
 for(let i=0;i<width*height;i++)for(let c=0;c<3;c++)rgb[3*i+c]=Math.round(255+(data[4*i+c]-255)*data[i*4+3]/255);
 if(!times.length)predict(rgb,width,height);
 const start=performance.now(),p=predict(rgb,width,height);
 times.push(performance.now()-start);console.log(file,p.toFixed(5),times.at(-1).toFixed(1));
 }
 times.sort((a,b)=>a-b);console.log('median ms',(times[7]+times[8])/2,'p95 ms',times[15],'maxRSS KiB',process.resourceUsage().maxRSS);
}
main().catch(e=>{console.error(e.message);process.exitCode=1});
