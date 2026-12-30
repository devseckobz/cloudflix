/**
 * Return completed, searchable, stable movie pages.
 * @template {{hash: string, title: string, year: string, status: string}} T
 * @param {T[]} movies
 * @param {string} search
 * @param {number} requestedPage
 * @param {number} [pageSize]
 * @param {'title'|'recent'} [order]
 */
export function selectLibraryPage(movies,search,requestedPage,pageSize=10,order='title'){
 const query=search.trim().toLocaleLowerCase()
 const filtered=movies.filter(m=>m.status==='completed')
  .filter(m=>!query || m.title.toLocaleLowerCase().includes(query) || m.year.toLocaleLowerCase().includes(query))
 // The server returns queue order, oldest first.
 if(order==='recent')filtered.reverse()
 else filtered.sort((a,b)=>a.title.localeCompare(b.title,undefined,{sensitivity:'base'})||a.year.localeCompare(b.year)||a.hash.localeCompare(b.hash))
 const total=filtered.length
 const size=Number.isSafeInteger(pageSize) && pageSize>0?pageSize:10
 const totalPages=Math.max(1,Math.ceil(total/size))
 const selected=Number.isFinite(requestedPage)?Math.trunc(requestedPage):1
 const page=Math.max(1,Math.min(totalPages,selected))
 const start=(page-1)*size
 const pagesVisible=Math.min(totalPages,5)
 const firstPage=Math.max(1,Math.min(page-2,totalPages-pagesVisible+1))
 const pages=Array.from({length:pagesVisible},(_,i)=>firstPage+i)
 const compactStart=Math.max(0,Math.min(page-firstPage-1,pages.length-3))
 const compactPages=pages.slice(compactStart,compactStart+3)
 return {movies:filtered.slice(start,start+size),total,totalPages,page,pages,compactPages,from:total?start+1:0,to:Math.min(start+size,total)}
}

/** @param {{status: string}[]} movies */
export function countDownloading(movies){
 return movies.filter(m=>m.status==='downloading').length
}

/** @param {{hash:string,status:string,progress:number,completed:number,title:string,year:string,genre:string,poster:string,backdrop:string,rating:number,size:number,error?:string,hasOverview?:boolean,ownershipPending?:boolean,converted?:boolean,files?:unknown[]}[]} movies */
export function movieSignature(movies){
 return JSON.stringify(movies.map(m=>[m.hash,m.status,m.progress,m.completed,m.title,m.year,m.genre,m.poster,m.backdrop,m.rating,m.size,m.hasOverview,m.ownershipPending,m.error||'',Boolean(m.converted),m.files]))
}
