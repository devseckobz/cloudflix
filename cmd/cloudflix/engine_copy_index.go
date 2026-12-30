package main

import (
 "context"
 "encoding/binary"
 "io"
 "math"
 "math/bits"
 "strings"
)

// Read container indexes instead of scanning packets or decoding frames. Refuse
// absent or ambiguous indexes. The adaptive encoder can still seek these files.
const maxIndexBytes=16<<20
const maxKeyframes=100000

// Bound cumulative work even if the file repeats offsets or index elements.
type indexReader struct{
 ctx context.Context
 source io.ReaderAt
 remaining int
}

func (r *indexReader)ReadAt(b []byte,at int64)(int,error){
 if err:=r.ctx.Err();err!=nil{return 0,err}
 if len(b)>r.remaining{return 0,io.ErrUnexpectedEOF}
 r.remaining-=len(b)
 return r.source.ReadAt(b,at)
}

func copyCuts(ctx context.Context,r io.ReaderAt,size int64,path string,duration float64)[]float64{
 if size<=0 || !(duration>0 && duration<=86400){return nil}
 r=&indexReader{ctx,r,maxIndexBytes}
 var keys []float64
 if strings.HasSuffix(strings.ToLower(path),".mkv"){keys=matroskaKeys(ctx,r,size)}else{keys=mp4Keys(ctx,r,size)}
 if len(keys)==0 || keys[0]<0 || keys[0]>0.1{return nil}
 cuts:=[]float64{0}
 for i,pos:=range keys{
  if pos>=duration || i>0 && pos<=keys[i-1]{return nil}
  last:=cuts[len(cuts)-1]
  // Keep short GOPs together, while limiting the amount of work per request.
  if pos-last>=2.5 && duration-pos>=0.25{cuts=append(cuts,pos)}
 }
 cuts=append(cuts,duration)
 for i:=1;i<len(cuts);i++{
  if cuts[i]-cuts[i-1]>15{return nil}
 }
 return cuts
}

// Only use an advanced input seek at a verified Matroska video cue.
// Keep the normal accurate seek for missing, ambiguous or dense tables.
func (p *hlsPlayback) seekAtCue(ctx context.Context,r io.ReaderAt,index int)bool{
 if p.seek==nil || index<=0 || index>=p.segments || p.source==nil{return false}
 p.seek.once.Do(func(){
  keys:=matroskaKeys(ctx,&indexReader{ctx,r,maxIndexBytes},p.source.Size())
  if len(keys)<2 || keys[0]!=0{return}
  aligned:=make([]bool,p.segments)
  for i:=1;i<len(keys);i++{
   pos:=keys[i]
   if pos<=keys[i-1] || pos>=p.duration{return}
   segment:=int(pos/hlsSegmentSeconds)
   if segment<=0 || segment>=p.segments || pos!=float64(segment*hlsSegmentSeconds){continue}
   next:=p.duration
   if i+1<len(keys){next=keys[i+1]}
   if next-pos>=0.5{aligned[segment]=true}
  }
  p.seek.aligned=aligned
 })
 return index<len(p.seek.aligned) && p.seek.aligned[index]
}

func readIndex(r io.ReaderAt,at,n int64)[]byte{
 if n<1 || n>maxIndexBytes{return nil}
 if source,ok:=r.(*indexReader);ok && (source.ctx.Err()!=nil || n>int64(source.remaining)){return nil}
 b:=make([]byte,n)
 if _,err:=r.ReadAt(b,at);err!=nil{return nil}
 return b
}

// Matroska element IDs include the marker bit. Lengths exclude it.
func ebmlNumber(b []byte,id bool)(int64,int){
 if len(b)==0 || b[0]==0{return 0,0}
 n:=bits.LeadingZeros8(b[0])+1
 if n>len(b) || id && n>4{return 0,0}
 v:=int64(b[0])
 if !id{v^=128>>(n-1)}
 for _,c:=range b[1:n]{v=v*256+int64(c)}
 return v,n
}

func ebmlHeader(b []byte)(id,size int64,n int){
 id,m:=ebmlNumber(b,true)
 size,k:=ebmlNumber(b[m:],false)
 if m==0 || k==0{return 0,0,0}
 return id,size,m+k
}

func element(b []byte,want int64)([]byte,[]byte){
 for len(b)>0{
  id,size,n:=ebmlHeader(b)
  if n==0 || size>int64(len(b)-n){break}
  data:=b[n:n+int(size)]
  b=b[n+int(size):]
  if id==want{return data,b}
 }
 return nil,nil
}

func ebmlUint(b []byte,id int64)int64{
 data,_:=element(b,id)
 if len(data)==0 || len(data)>7{return -1}
 var v int64
 for _,c:=range data{v=v*256+int64(c)}
 return v
}

func matroskaKeys(ctx context.Context,r io.ReaderAt,size int64)[]float64{
 var header [12]byte
 var offset,base,track int64
 scale:=int64(1000000)
 var cues []byte
 for count:=0;count<4096 && offset<size;count++{
  if ctx.Err()!=nil{return nil}
  if _,err:=r.ReadAt(header[:],offset);err!=nil{return nil}
  id,length,n:=ebmlHeader(header[:])
  offset+=int64(n)
  if n==0 || length>size-offset{return nil}
  switch id{
  case 0x18538067: // Segment
   base=offset
   continue
  case 0x114d9b74: // SeekHead
   data:=readIndex(r,offset,min(length,65536))
   for len(data)>0{
    entry,rest:=element(data,0x4dbb)
    data=rest
    if ebmlUint(entry,0x53ab)!=0x1c53bb6b{continue}
    pos:=base+ebmlUint(entry,0x53ac)
    if pos<=base || pos>=size{continue}
    if _,err:=r.ReadAt(header[:],pos);err!=nil{continue}
    typ,count,skip:=ebmlHeader(header[:])
    if typ==0x1c53bb6b{cues=readIndex(r,pos+int64(skip),count)}
    break
   }
  case 0x1549a966: // Info
   if length>65536{return nil}
   if unit:=ebmlUint(readIndex(r,offset,length),0x2ad7b1);unit>0{scale=unit}
  case 0x1654ae6b: // Tracks
   data:=readIndex(r,offset,min(length,65536))
   for len(data)>0{
    entry,rest:=element(data,0xae)
    data=rest
    if ebmlUint(entry,0x83)==1{track=ebmlUint(entry,0xd7);break}
   }
  case 0x1c53bb6b:cues=readIndex(r,offset,length)
  }
  if track>0 && len(cues)>0{break}
  offset+=length
 }
 if track<=0{return nil}
 var keys []float64
 for len(cues)>0{
  point,rest:=element(cues,0xbb)
  cues=rest
  ts:=ebmlUint(point,0xb3)
  if ts<0{return nil}
  for len(point)>0{
   pos,tail:=element(point,0xb7)
   point=tail
   if ebmlUint(pos,0xf7)!=track{continue}
   keys=append(keys,float64(ts)*float64(scale)/1e9)
   if len(keys)>maxKeyframes{return nil}
   break
  }
 }
 return keys
}

func atom(b []byte,want string)([]byte,[]byte){
 for len(b)>=8{
  n:=int(binary.BigEndian.Uint32(b))
  if n<8 || n>len(b){break}
  if string(b[4:8])==want{return b[8:n],b[n:]}
  b=b[n:]
 }
 return nil,nil
}

func mp4Keys(ctx context.Context,r io.ReaderAt,size int64)[]float64{
 var moov []byte
 var offset int64
 for count:=0;offset<size && count<256;count++{
  var h [16]byte
  if ctx.Err()!=nil{return nil}
  if _,err:=r.ReadAt(h[:],offset);err!=nil{return nil}
  n,skip:=int64(binary.BigEndian.Uint32(h[:])),int64(8)
  if n==1{n,skip=int64(binary.BigEndian.Uint64(h[8:])),16}
  if n<skip || n>size-offset{return nil}
  if string(h[4:8])=="moov"{moov=readIndex(r,offset+skip,n-skip);break}
  offset+=n
 }
 for len(moov)>0{
  trak,rest:=atom(moov,"trak")
  moov=rest
  mdia,_:=atom(trak,"mdia")
  hdlr,_:=atom(mdia,"hdlr")
  if len(hdlr)<12 || string(hdlr[8:12])!="vide"{continue}
  mdhd,_:=atom(mdia,"mdhd")
  if len(mdhd)<24{return nil}
  tick:=12
  if mdhd[0]==1{tick=20}
  scale:=binary.BigEndian.Uint32(mdhd[tick:])
  if scale==0{return nil}
  minf,_:=atom(mdia,"minf")
  stbl,_:=atom(minf,"stbl")
  return syncSamples(stbl,float64(scale))
 }
 return nil
}

type timingTable struct{
 data []byte
 end uint64
 value int64
}

// Decode compressed runs in stts/ctts only up to the next sync sample.
func (t *timingTable) advance(sample uint64)(int64,bool){
 var delta int64
 if t.end>sample{return 0,false}
 for t.end<sample{
  if len(t.data)<8{return 0,false}
  count:=uint64(binary.BigEndian.Uint32(t.data))
  skip:=min(count,sample-t.end)
  t.value=int64(binary.BigEndian.Uint32(t.data[4:]))
  if count==0 || t.value>math.MaxInt32 || skip>10000000{return 0,false}
  delta+=int64(skip)*t.value
  t.end+=skip
  if skip<count{binary.BigEndian.PutUint32(t.data,uint32(count-skip))}else{t.data=t.data[8:]}
 }
 return delta,true
}

func syncSamples(stbl []byte,scale float64)[]float64{
 be:=binary.BigEndian
 sync,_:=atom(stbl,"stss")
 stts,_:=atom(stbl,"stts")
 ctts,_:=atom(stbl,"ctts")
 if len(sync)<12 || len(stts)<16{return nil}
 count:=int(be.Uint32(sync[4:]))
 if count>maxKeyframes || count>(len(sync)-8)/4{return nil}
 dt:=timingTable{data:stts[8:]}
 ct:=timingTable{}
 if ctts!=nil{
  if len(ctts)<16 || ctts[0]!=0{return nil}
  ct.data=ctts[8:]
 }
 var dts,origin int64
 keys:=make([]float64,0,count)
 for i:=0;i<count;i++{
  sample:=uint64(be.Uint32(sync[8+4*i:]))
  if sample==0 || sample>10000000 || i==0 && sample!=1{return nil}
  delta,ok:=dt.advance(sample-1)
  if !ok{return nil}
  dts+=delta
  if ctts!=nil{
   if _,ok:=ct.advance(sample);!ok{return nil}
  }
  pts:=dts+ct.value
  if i==0{origin=pts}
  keys=append(keys,float64(pts-origin)/scale)
 }
 return keys
}
