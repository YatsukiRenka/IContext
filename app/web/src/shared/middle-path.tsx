import { Tooltip } from "@fluentui/react-components";

export function MiddlePath({ path, className = "" }: { path: string; className?: string }) {
  const split = Math.max(path.lastIndexOf("\\"), path.lastIndexOf("/"), path.length - 18);
  return <Tooltip relationship="description" content={path}><span className={"middle-path " + className} title={path} aria-label={path}>
    <span className="middle-path-prefix">{split > 0 ? path.slice(0, split) : ""}</span><span className="middle-path-suffix">{split > 0 ? path.slice(split) : path}</span>
  </span></Tooltip>;
}
