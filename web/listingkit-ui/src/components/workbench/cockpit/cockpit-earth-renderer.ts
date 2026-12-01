const vertexSource = `
attribute vec2 aPoint;
varying vec2 point;

void main() {
  point = aPoint;
  gl_Position = vec4(aPoint, 0.0, 1.0);
}
`;

const fragmentSource = `
precision highp float;
varying vec2 point;
uniform sampler2D uSurface;
uniform float uTurn;

const float PI = 3.141592653589793;

void main() {
  float radiusSquared = dot(point, point);
  if (radiusSquared >= 1.0) discard;

  // Reconstruct the visible hemisphere, tilted 12 degrees toward the north.
  vec3 normal = vec3(point, sqrt(1.0 - radiusSquared));
  float north = normal.y * 0.978148 + normal.z * 0.207912;
  float forward = normal.z * 0.978148 - normal.y * 0.207912;
  float longitude = atan(normal.x, forward) / (2.0 * PI);
  float latitude = acos(clamp(north, -1.0, 1.0)) / PI;
  vec3 surface = texture2D(uSurface, vec2(longitude + uTurn + 0.5, latitude)).rgb;

  float diffuse = max(dot(normal, normalize(vec3(-0.50, 0.44, 0.75))), 0.0);
  float rim = pow(1.0 - normal.z, 5.0);
  vec3 lit = surface * (0.72 + 0.26 * diffuse) + rim * vec3(0.04, 0.11, 0.26);
  float alpha = 1.0 - smoothstep(0.986, 1.0, sqrt(radiusSquared));
  gl_FragColor = vec4(lit * alpha, alpha);
}
`;

function compile(gl: WebGLRenderingContext, kind: number, source: string) {
  const shader = gl.createShader(kind);
  if (!shader) return null;
  gl.shaderSource(shader, source);
  gl.compileShader(shader);
  if (gl.getShaderParameter(shader, gl.COMPILE_STATUS)) return shader;
  gl.deleteShader(shader);
  return null;
}

export function createEarthRenderer(canvas: HTMLCanvasElement, image: HTMLImageElement) {
  const gl = canvas.getContext("webgl", { alpha: true, antialias: false, depth: false, powerPreference: "low-power" });
  if (!gl) return null;

  const vertex = compile(gl, gl.VERTEX_SHADER, vertexSource);
  const fragment = compile(gl, gl.FRAGMENT_SHADER, fragmentSource);
  const program = gl.createProgram();
  const buffer = gl.createBuffer();
  const texture = gl.createTexture();
  const dispose = () => {
    gl.deleteTexture(texture);
    gl.deleteBuffer(buffer);
    gl.deleteProgram(program);
  };

  if (!vertex || !fragment || !program || !buffer || !texture) {
    gl.deleteShader(vertex);
    gl.deleteShader(fragment);
    dispose();
    return null;
  }

  gl.attachShader(program, vertex);
  gl.attachShader(program, fragment);
  gl.linkProgram(program);
  gl.deleteShader(vertex);
  gl.deleteShader(fragment);
  if (!gl.getProgramParameter(program, gl.LINK_STATUS)) {
    dispose();
    return null;
  }

  gl.useProgram(program);
  gl.bindBuffer(gl.ARRAY_BUFFER, buffer);
  gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
  const point = gl.getAttribLocation(program, "aPoint");
  gl.enableVertexAttribArray(point);
  gl.vertexAttribPointer(point, 2, gl.FLOAT, false, 0, 0);

  gl.bindTexture(gl.TEXTURE_2D, texture);
  gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGB, gl.RGB, gl.UNSIGNED_BYTE, image);
  // The power-of-two texture wraps east and west across the same meridian.
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
  gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
  gl.generateMipmap(gl.TEXTURE_2D);
  if (gl.getError() !== gl.NO_ERROR) {
    dispose();
    return null;
  }

  gl.uniform1i(gl.getUniformLocation(program, "uSurface"), 0);
  const turn = gl.getUniformLocation(program, "uTurn");

  return {
    resize(size: number) {
      if (canvas.width !== size || canvas.height !== size) {
        canvas.width = size;
        canvas.height = size;
      }
      gl.viewport(0, 0, size, size);
    },
    draw(phase: number) {
      gl.clear(gl.COLOR_BUFFER_BIT);
      gl.uniform1f(turn, phase);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
    },
    dispose,
  };
}
