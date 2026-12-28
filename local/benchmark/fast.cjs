const tf=require('@tensorflow/tfjs'), nsfw=require('nsfwjs'), fs=require('fs'), {PNG}=require('pngjs'),crypto=require('crypto');
async function main(){
 const modelName=process.argv[2],folder='node_modules/nsfwjs/dist/models/'+(modelName==='MobileNetV2'?'mobilenet_v2':'mobilenet_v2_mid');
 const weights=Buffer.concat(fs.readdirSync(folder).filter(x=>x.startsWith('group')).sort().map(f=>Buffer.from(require('./'+folder+'/'+f),'base64')));
 console.log(modelName,weights.length,crypto.createHash('sha256').update(weights).digest('hex'));
 require('@tensorflow/tfjs-backend-wasm').setThreadsCount(1);await tf.setBackend('wasm');const model=await nsfw.load(modelName);
 let times=[],counts={SFW:0,NSFW:0,review:0};
 for(const file of fs.readdirSync('samples').filter(x=>x.endsWith('.png')).sort()){
 const {width,height,data}=PNG.sync.read(fs.readFileSync('samples/'+file));
 const input=new Int32Array(width*height*3);
 for(let i=0;i<width*height;i++) for(let j=0;j<3;j++)input[i*3+j]=Math.round(255+(data[4*i+j]-255)*data[4*i+3]/255);
 const t=tf.tensor3d(input,[height,width,3],'int32');
 if(!times.length) await model.classify(t,5);
 const start=performance.now(),results=await model.classify(t,5);
 times.push(performance.now()-start); t.dispose();
 const score=results.filter(x=>['Porn','Sexy','Hentai'].includes(x.className)).reduce((a,x)=>a+x.probability,0);
 if(!Number.isFinite(score)||results.length!==5)throw Error('bad model output');
 const label=score<=.05?'SFW':score>=.9?'NSFW':'review';counts[label]++;
 console.log(file,score.toFixed(5),label,times.at(-1).toFixed(1));
 }
 times.sort((a,b)=>a-b);console.log(counts,'median ms',(times[7]+times[8])/2,'p95 ms',times[15],'maxRSS KiB',process.resourceUsage().maxRSS);
}
main().catch(e=>{console.error(e.message);process.exitCode=1});
