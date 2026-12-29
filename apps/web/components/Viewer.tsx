"use client";
import { OrbitControls, useGLTF } from "@react-three/drei";
import { Canvas, useThree } from "@react-three/fiber";
import { Component, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { type Mesh, MeshStandardMaterial, Spherical, Vector3 } from "three";
import type { OrbitControls as Controls } from "three-stdlib";

type Look = { texture: boolean; wireframe: boolean };

function Model({ url, texture, wireframe, onReady }: Look & { url: string; onReady: () => void }) {
  // false, false: no Draco or Meshopt, whose decoders would load from a CDN.
  const { scene } = useGLTF(url, false, false);
  const invalidate = useThree((s) => s.invalidate);
  const plain = useMemo(() => new MeshStandardMaterial({ color: "#9fb8c4", roughness: 0.85 }), []);
  const original = useRef(new Map<Mesh, Mesh["material"]>());
  useEffect(() => {
    scene.traverse((o) => {
      const m = o as Mesh;
      if (!m.isMesh) return;
      if (!original.current.has(m)) original.current.set(m, m.material);
      const mat = (texture ? original.current.get(m)! : plain) as MeshStandardMaterial;
      mat.wireframe = wireframe;
      m.material = mat;
    });
    invalidate();
  }, [scene, texture, wireframe, plain, invalidate]);
  useEffect(() => {
    onReady();
    const meshes = original.current;
    return () => { meshes.forEach((mat, m) => { m.material = mat; (mat as MeshStandardMaterial).wireframe = false; }); plain.dispose(); };
  }, [onReady, plain]);
  return <primitive object={scene} />;
}

class Boundary extends Component<{ children: React.ReactNode; onError: () => void }> {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  componentDidCatch() { this.props.onError(); }
  render() { return this.state.failed ? null : this.props.children; }
}

const HOME: [number, number, number] = [0.45, 0.25, 1.75];

function hasWebGL() {
  try { return !!document.createElement("canvas").getContext("webgl2"); } catch { return false; }
}

export default function Viewer({ url, name, onUnavailable }: { url: string; name: string; onUnavailable: () => void }) {
  const box = useRef<HTMLDivElement>(null);
  const controls = useRef<Controls>(null);
  const [supported] = useState(hasWebGL);
  const [state, setState] = useState<"loading" | "ready" | "failed">("loading");
  const [look, setLook] = useState<Look>({ texture: true, wireframe: false });
  const [full, setFull] = useState(false);
  const ready = useRef(() => setState("ready")).current;

  useEffect(() => {
    const f = () => setFull(document.fullscreenElement === box.current);
    document.addEventListener("fullscreenchange", f);
    return () => document.removeEventListener("fullscreenchange", f);
  }, []);

  const move = (turn: number, tilt: number, zoom: number) => {
    const c = controls.current;
    if (!c) return;
    const offset = c.object.position.clone().sub(c.target);
    const s = new Spherical().setFromVector3(offset);
    s.theta += turn;
    s.phi = Math.min(Math.PI - 0.05, Math.max(0.05, s.phi + tilt));
    s.radius = Math.min(c.maxDistance, Math.max(c.minDistance, s.radius * zoom));
    c.object.position.copy(c.target).add(new Vector3().setFromSpherical(s));
    c.update();
  };
  const reset = () => controls.current?.reset();

  const onKey = (e: React.KeyboardEvent) => {
    const step = 0.2;
    const act: Record<string, () => void> = {
      ArrowLeft: () => move(-step, 0, 1), ArrowRight: () => move(step, 0, 1), ArrowUp: () => move(0, -step, 1), ArrowDown: () => move(0, step, 1),
      "+": () => move(0, 0, 0.85), "=": () => move(0, 0, 0.85), "-": () => move(0, 0, 1.18), "0": reset,
    };
    const f = act[e.key];
    if (f && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); f(); }
  };

  if (!supported || state === "failed") {
    return (
      <div className="stage-note" role="alert">
        <p>{supported ? "The 3D model could not be loaded." : "This browser can’t show 3D models."}</p>
        <button onClick={onUnavailable}>Show the photo</button>
      </div>
    );
  }
  return (
    <div className="viewer" ref={box} data-state={state}>
      <div className="viewer-canvas" tabIndex={0} role="application" onKeyDown={onKey}
        aria-label={`3D model of ${name}. Arrow keys turn it, plus and minus zoom, zero resets.`}>
        <Boundary onError={() => setState("failed")}>
          <Canvas frameloop="demand" dpr={[1, 2]} camera={{ position: HOME, fov: 38, near: 0.01, far: 20 }}>
            <hemisphereLight args={["#dff6ff", "#12324a", 2.2]} />
            <directionalLight position={[1.5, 3, 2.5]} intensity={2.2} />
            <directionalLight position={[-2, 1, -2]} intensity={0.8} color="#7fd4e8" />
            <Suspense fallback={null}><Model url={url} {...look} onReady={ready} /></Suspense>
            <OrbitControls ref={controls} makeDefault enableDamping={false} minDistance={0.6} maxDistance={4} />
          </Canvas>
        </Boundary>
      </div>
      {state === "loading" ? <p className="stage-note over">Loading the model…</p> : null}
      <div className="viewer-tools" role="toolbar" aria-label="Model controls">
        <button onClick={() => move(-0.4, 0, 1)}>Turn left</button>
        <button onClick={() => move(0.4, 0, 1)}>Turn right</button>
        <button onClick={() => move(0, 0, 0.8)}>Zoom in</button>
        <button onClick={() => move(0, 0, 1.25)}>Zoom out</button>
        <button onClick={reset}>Reset</button>
        <button aria-pressed={look.texture} onClick={() => setLook((l) => ({ ...l, texture: !l.texture }))}>Colour</button>
        <button aria-pressed={look.wireframe} onClick={() => setLook((l) => ({ ...l, wireframe: !l.wireframe }))}>Wireframe</button>
        <button onClick={() => (full ? document.exitFullscreen() : box.current?.requestFullscreen?.())}>{full ? "Exit full screen" : "Full screen"}</button>
      </div>
    </div>
  );
}
