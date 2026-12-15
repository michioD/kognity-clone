import { CourseSummary } from "@/lib/api";

// Keep a course's accent and illustration consistent across the library and its workspace.
export function subject({ title, id }: CourseSummary) {
  if (/machine|learning|neural|network|artificial intelligence/i.test(title)) return "network";
  if (/engineer|mechanic|design|architecture/i.test(title)) return "layers";
  if (/operating|program|computer science|software|algorithm|code/i.test(title)) return "terminal";
  if (/hardware|electr|circuit|processor/i.test(title)) return "chip";
  if (/math|calcul|statistic|algebra|analysis/i.test(title)) return "graph";
  if (/phys|chem|bio|science/i.test(title)) return "atom";
  return ["book", "layers", "atom", "graph"][id % 4];
}

export function courseTitle({ title, code }: CourseSummary) {
  const name = title.trim();
  return name.toLowerCase().startsWith(code.toLowerCase() + " ") ? name.slice(code.length + 1) : name;
}

export function studyTime(hours: number) {
  const minutes = Math.round(hours * 60);
  if (!minutes) return "0h";
  return [minutes >= 60 ? Math.floor(minutes / 60) + "h" : "", minutes % 60 ? minutes % 60 + "m" : ""].filter(Boolean).join(" ");
}

const outline = "var(--subject)";
const light = "var(--paper)";
const tint = "var(--tint)";

function Diagram({ kind }: { kind: string }) {
  switch (kind) {
    case "network": {
      const layers = [[29, 61, 93], [14, 46, 78, 110], [29, 61, 93], [45, 77]];
      return <>
        {layers.slice(1).map((layer, i) => layer.map(y => layers[i].map(start =>
          <path key={i+"-"+start+"-"+y} d={`M${30+i*46} ${start}L${76+i*46} ${y}`} strokeWidth="1.3" opacity=".8" />
        )))}
        {layers.map((layer, i) => layer.map((y, j) =>
          <circle key={i+"-"+j} cx={30+i*46} cy={y} r={8} fill={(i+j)%3 === 1 ? outline : light} />
        ))}
      </>;
    }
    case "layers":
      return <>
        <path strokeDasharray="3 5" strokeWidth="1.4" d="M22 51l78 41 78-41M22 79l78-41 78 41M48 30v58m104-58v58M100 0v124"/>
        {[0,1,2].map(i => <g key={i} transform={`translate(0 ${-i*22})`}>
          <path fill={tint} d="M48 82v8l52 27 52-27v-8"/>
          <path fill={outline} d="M100 109v8l52-27v-8Z"/>
          <path fill={light} d="M48 82l52-27 52 27-52 27Z"/>
          <path d="M74 69l52 26m0-26L74 95" strokeWidth="1.1" opacity=".6"/>
        </g>)}
        <path fill={tint} d="M74 25l26-14 26 14-26 13Z"/>
      </>;
    case "terminal":
      return <g transform="rotate(-7 100 62)">
        <rect x="72" y="12" width="93" height="73" rx="8" fill={tint}/>
        <rect x="55" y="25" width="93" height="73" rx="8" fill={light}/>
        <rect x="38" y="38" width="93" height="73" rx="8" fill={light}/>
        <path d="M38 54h93M59 69l12 10-12 10m21 0h19" strokeWidth="3"/>
        {[49,57,65].map(x => <circle cx={x} cy="46" r="1.5" key={x} fill={outline}/>)}
        <path d="M111 83l13 39 5-15 17-3Z" fill={tint} />
      </g>;
    case "chip":
      return <g transform="rotate(-12 100 60)">
        {[0,90,180,270].map(angle => <path key={angle} transform={`rotate(${angle} 100 60)`} d="M76 25v-9l-9-9m21 18V10m12 15V3m12 22V10m12 15v-9l9-9"/>)}
        <rect x="63" y="23" width="74" height="74" rx="9" fill={light}/>
        <rect x="76" y="36" width="48" height="48" rx="4" fill={tint}/>
        <path d="M85 45h30v30H85z" fill={outline}/>
        <circle cx="70" cy="30" r="1.6"/>
      </g>;
    case "atom":
      return <>
        {[0,60,120].map(a => <g transform={`rotate(${a} 100 60)`} key={a}>
          <ellipse cx="100" cy="60" rx="60" ry="22"/><circle cx="40" cy="60" r="5" fill={light}/>
        </g>)}
        <circle cx="100" cy="60" r="10" fill={outline}/>
      </>;
    case "graph":
      return <>
        <path d="M23 60h154l-7-6m7 6-7 6M100 112V9l-6 7m6-7 6 7"/>
        <path d="M29 82Q60-42 100 60t71-22" strokeWidth="3"/>
        <circle cx="100" cy="60" r="6" fill={light}/>
      </>;
    default:
      return <g transform="rotate(-9 100 60)">
        <path d="M39 29q35-9 61 6 28-14 61-6v74q-32-7-61 6-28-13-61-6Z" fill={tint}/>
        <path d="M46 21q31-8 54 11 25-18 54-11v74q-32-5-54 9-27-13-54-9Zm54 12v71" fill={light}/>
        <path d="M58 41q14-3 29 5m-29 10q14-3 29 5m-29 10q14-3 29 5m26-30q14-8 29-5m-29 20q14-8 29-5m-29 20q14-8 29-5"/>
      </g>;
  }
}

export function CourseArt({ course }: { course: CourseSummary }) {
  return (
    <div className="course-art" aria-hidden="true">
      <svg viewBox="0 0 200 122" stroke="currentColor" strokeWidth="2.2" strokeLinejoin="round" strokeLinecap="round" fill="none">
        <path d="M12 52h10m-5-5v10M170 17h12m-6-6v12M157 103h8m-4-4v8" strokeWidth="1.8"/>
        <circle cx="23" cy="86" r="2" /><circle cx="186" cy="68" r="3" />
        <Diagram kind={subject(course)}/>
      </svg>
    </div>
  );
}
