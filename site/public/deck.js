// usemagpie.ai/cards, built by site/deck/build.mjs from deck/ (source 1cccf54010bd9248); three.js, MIT, (c) 2010-2026 three.js authors
var nu="187";var iu=0,ll=1,su=2;var vr=1,ru=2,ks=3,Gs=0,xn=1,Xn=2,ss=0,yr=1,Hs=2,cl=3,hl=4,Aa=5;var Vs=100,au=101,ou=102,lu=103,cu=104,hu=200,Ra=201,uu=202,du=203,fu=204,pu=205,mu=206,gu=207,_u=208,xu=209,vu=210,yu=211,Mu=212,Ca=213,Su=214,bu=0,Eu=1,Tu=2,ul=3,wu=4,Au=5,Ru=6,Cu=7,Iu=0,Pu=1,Lu=2,mi=0,dl=1,fl=2,pl=3,ml=4,gl=5,_l=6,Mr=7;var Sr=301,Ws=302,Ia=303,Pa=304,Nu=1e3,La=1001,Du=1002,ki=1003,Uu=1004;var br=1005;var bn=1006,Na=1007;var Gi=1008;var ii=1009,Fu=1010,Ou=1011,Er=1012,xl=1013,Hi=1014,Ai=1015,qn=1016,vl=1017,yl=1018,rs=1020,Bu=35902,zu=35899,ku=1021,Gu=1022,Ri=1023,Xs=1026,Vi=1027,Hu=1028,Ml=1029,as=1030,Sl=1031;var bl=1033,Da=33776,Ua=33777,Fa=33778,Oa=33779,El=35840,Tl=35841,wl=35842,Al=35843,Rl=36196,Cl=37492,Il=37496,Pl=37488,Ll=37489,Ba=37490,Nl=37491,Dl=37808,Ul=37809,Fl=37810,Ol=37811,Bl=37812,zl=37813,kl=37814,Gl=37815,Hl=37816,Vl=37817,Wl=37818,Xl=37819,ql=37820,Yl=37821,Zl=36492,Jl=36494,$l=36495,Kl=36283,Ql=36284,za=36285,jl=36286;var tc=0,Vu=1,os="",qs="srgb",ec="srgb-linear",nc="linear",Fe="srgb";var Wu=512,Xu=513,qu=514,ic=515,Yu=516,Zu=517,sc=518,rc=519;var ka=35048;var ac="300 es",oc=2e3;function Yf(t){for(let e=t.length-1;e>=0;--e)if(t[e]>=65535)return!0;return!1}function Zf(t){return ArrayBuffer.isView(t)&&!(t instanceof DataView)}function mr(t){return document.createElementNS("http://www.w3.org/1999/xhtml",t)}function Ju(){let t=mr("canvas");return t.style.display="block",t}var Mh={},Bs=null;function lc(...t){let e="THREE."+t.shift();if(Bs)Bs("log",e,...t);else console.log(e,...t)}function $u(t){let e=t[0];if(typeof e==="string"&&e.startsWith("TSL:")){let n=t[1];if(n&&n.isStackTrace)t[0]+=" "+n.getLocation();else t[1]='Stack trace not available. Enable "THREE.Node.captureStackTrace" to capture stack traces.'}return t}function te(...t){t=$u(t);let e="THREE."+t.shift();if(Bs)Bs("warn",e,...t);else{let n=t[0];if(n&&n.isStackTrace)console.warn(n.getError(e));else console.warn(e,...t)}}function ee(...t){t=$u(t);let e="THREE."+t.shift();if(Bs)Bs("error",e,...t);else{let n=t[0];if(n&&n.isStackTrace)console.error(n.getError(e));else console.error(e,...t)}}function es(...t){let e=t.join(" ");if(e in Mh)return;Mh[e]=!0,te(...t)}function Ku(t,e,n){return new Promise(function(i,s){function r(){switch(t.clientWaitSync(e,t.SYNC_FLUSH_COMMANDS_BIT,0)){case t.WAIT_FAILED:s();break;case t.TIMEOUT_EXPIRED:setTimeout(r,n);break;default:i()}}setTimeout(r,n)})}var Qu={[0]:0,[2]:6,[4]:4,[3]:5,[1]:1,[6]:2,[7]:7,[5]:3};class Ci{addEventListener(t,e){if(this._listeners===void 0)this._listeners={};let n=this._listeners;if(n[t]===void 0)n[t]=[];if(n[t].indexOf(e)===-1)n[t].push(e)}hasEventListener(t,e){let n=this._listeners;if(n===void 0)return!1;return n[t]!==void 0&&n[t].indexOf(e)!==-1}removeEventListener(t,e){let n=this._listeners;if(n===void 0)return;let i=n[t];if(i!==void 0){let s=i.indexOf(e);if(s!==-1)i.splice(s,1)}}dispatchEvent(t){let e=this._listeners;if(e===void 0)return;let n=e[t.type];if(n!==void 0){t.target=this;let i=n.slice(0);for(let s=0,r=i.length;s<r;s++)i[s].call(this,t);t.target=null}}}var gn=["00","01","02","03","04","05","06","07","08","09","0a","0b","0c","0d","0e","0f","10","11","12","13","14","15","16","17","18","19","1a","1b","1c","1d","1e","1f","20","21","22","23","24","25","26","27","28","29","2a","2b","2c","2d","2e","2f","30","31","32","33","34","35","36","37","38","39","3a","3b","3c","3d","3e","3f","40","41","42","43","44","45","46","47","48","49","4a","4b","4c","4d","4e","4f","50","51","52","53","54","55","56","57","58","59","5a","5b","5c","5d","5e","5f","60","61","62","63","64","65","66","67","68","69","6a","6b","6c","6d","6e","6f","70","71","72","73","74","75","76","77","78","79","7a","7b","7c","7d","7e","7f","80","81","82","83","84","85","86","87","88","89","8a","8b","8c","8d","8e","8f","90","91","92","93","94","95","96","97","98","99","9a","9b","9c","9d","9e","9f","a0","a1","a2","a3","a4","a5","a6","a7","a8","a9","aa","ab","ac","ad","ae","af","b0","b1","b2","b3","b4","b5","b6","b7","b8","b9","ba","bb","bc","bd","be","bf","c0","c1","c2","c3","c4","c5","c6","c7","c8","c9","ca","cb","cc","cd","ce","cf","d0","d1","d2","d3","d4","d5","d6","d7","d8","d9","da","db","dc","dd","de","df","e0","e1","e2","e3","e4","e5","e6","e7","e8","e9","ea","eb","ec","ed","ee","ef","f0","f1","f2","f3","f4","f5","f6","f7","f8","f9","fa","fb","fc","fd","fe","ff"];var Lo=Math.PI/180,Ta=180/Math.PI;function Ys(){let t=Math.random()*4294967295|0,e=Math.random()*4294967295|0,n=Math.random()*4294967295|0,i=Math.random()*4294967295|0;return(gn[t&255]+gn[t>>8&255]+gn[t>>16&255]+gn[t>>24&255]+"-"+gn[e&255]+gn[e>>8&255]+"-"+gn[e>>16&15|64]+gn[e>>24&255]+"-"+gn[n&63|128]+gn[n>>8&255]+"-"+gn[n>>16&255]+gn[n>>24&255]+gn[i&255]+gn[i>>8&255]+gn[i>>16&255]+gn[i>>24&255]).toLowerCase()}function _e(t,e,n){return Math.max(e,Math.min(n,t))}function Jf(t,e){return(t%e+e)%e}function No(t,e,n){return(1-n)*t+n*e}function ju(t){return Math.pow(2,Math.floor(Math.log(t)/Math.LN2))}function cc(t){switch(t.constructor){case Uint32Array:return 4294967295;case Uint16Array:return 65535;case Uint8Array:case Uint8ClampedArray:return 255;case Int32Array:return 2147483647;case Int16Array:return 32767;case Int8Array:return 127;default:return}}function $f(t,e){if(e.constructor===Float32Array)return t;let n=cc(e);if(n===void 0)throw Error("THREE.MathUtils: Invalid component type.");return Math.max(t/n,-1)}function Kf(t,e){if(e.constructor===Float32Array)return t;let n=cc(e);if(n===void 0)throw Error("THREE.MathUtils: Invalid component type.");return Math.round(t*n)}class bt{static{this.prototype.isVector2=!0}constructor(t=0,e=0){this.x=t,this.y=e}get width(){return this.x}set width(t){this.x=t}get height(){return this.y}set height(t){this.y=t}set(t,e){return this.x=t,this.y=e,this}setScalar(t){return this.x=t,this.y=t,this}setX(t){return this.x=t,this}setY(t){return this.y=t,this}setComponent(t,e){switch(t){case 0:this.x=e;break;case 1:this.y=e;break;default:throw Error("THREE.Vector2: index is out of range: "+t)}return this}getComponent(t){switch(t){case 0:return this.x;case 1:return this.y;default:throw Error("THREE.Vector2: index is out of range: "+t)}}clone(){return new this.constructor(this.x,this.y)}copy(t){return this.x=t.x,this.y=t.y,this}add(t){return this.x+=t.x,this.y+=t.y,this}addScalar(t){return this.x+=t,this.y+=t,this}addVectors(t,e){return this.x=t.x+e.x,this.y=t.y+e.y,this}addScaledVector(t,e){return this.x+=t.x*e,this.y+=t.y*e,this}sub(t){return this.x-=t.x,this.y-=t.y,this}subScalar(t){return this.x-=t,this.y-=t,this}subVectors(t,e){return this.x=t.x-e.x,this.y=t.y-e.y,this}multiply(t){return this.x*=t.x,this.y*=t.y,this}multiplyScalar(t){return this.x*=t,this.y*=t,this}divide(t){return this.x/=t.x,this.y/=t.y,this}divideScalar(t){return this.multiplyScalar(1/t)}applyMatrix3(t){let e=this.x,n=this.y,i=t.elements;return this.x=i[0]*e+i[3]*n+i[6],this.y=i[1]*e+i[4]*n+i[7],this}min(t){return this.x=Math.min(this.x,t.x),this.y=Math.min(this.y,t.y),this}max(t){return this.x=Math.max(this.x,t.x),this.y=Math.max(this.y,t.y),this}clamp(t,e){return this.x=_e(this.x,t.x,e.x),this.y=_e(this.y,t.y,e.y),this}clampScalar(t,e){return this.x=_e(this.x,t,e),this.y=_e(this.y,t,e),this}clampLength(t,e){let n=this.length();return this.divideScalar(n||1).multiplyScalar(_e(n,t,e))}floor(){return this.x=Math.floor(this.x),this.y=Math.floor(this.y),this}ceil(){return this.x=Math.ceil(this.x),this.y=Math.ceil(this.y),this}round(){return this.x=Math.round(this.x),this.y=Math.round(this.y),this}roundToZero(){return this.x=Math.trunc(this.x),this.y=Math.trunc(this.y),this}negate(){return this.x=-this.x,this.y=-this.y,this}dot(t){return this.x*t.x+this.y*t.y}cross(t){return this.x*t.y-this.y*t.x}lengthSq(){return this.x*this.x+this.y*this.y}length(){return Math.sqrt(this.x*this.x+this.y*this.y)}manhattanLength(){return Math.abs(this.x)+Math.abs(this.y)}normalize(){return this.divideScalar(this.length()||1)}angle(){return Math.atan2(-this.y,-this.x)+Math.PI}angleTo(t){let e=Math.sqrt(this.lengthSq()*t.lengthSq());if(e===0)return Math.PI/2;let n=this.dot(t)/e;return Math.acos(_e(n,-1,1))}distanceTo(t){return Math.sqrt(this.distanceToSquared(t))}distanceToSquared(t){let e=this.x-t.x,n=this.y-t.y;return e*e+n*n}manhattanDistanceTo(t){return Math.abs(this.x-t.x)+Math.abs(this.y-t.y)}setLength(t){return this.normalize().multiplyScalar(t)}lerp(t,e){return this.x+=(t.x-this.x)*e,this.y+=(t.y-this.y)*e,this}lerpVectors(t,e,n){return this.x=t.x+(e.x-t.x)*n,this.y=t.y+(e.y-t.y)*n,this}equals(t){return t.x===this.x&&t.y===this.y}fromArray(t,e=0){return this.x=t[e],this.y=t[e+1],this}toArray(t=[],e=0){return t[e]=this.x,t[e+1]=this.y,t}fromBufferAttribute(t,e){return this.x=t.getX(e),this.y=t.getY(e),this}rotateAround(t,e){let n=Math.cos(e),i=Math.sin(e),s=this.x-t.x,r=this.y-t.y;return this.x=s*n-r*i+t.x,this.y=s*i+r*n+t.y,this}random(){return this.x=Math.random(),this.y=Math.random(),this}*[Symbol.iterator](){yield this.x,yield this.y}}class Ke{constructor(t=0,e=0,n=0,i=1){this.isQuaternion=!0,this._x=t,this._y=e,this._z=n,this._w=i}static slerpFlat(t,e,n,i,s,r,a){let o=n[i+0],l=n[i+1],c=n[i+2],u=n[i+3],d=s[r+0],h=s[r+1],f=s[r+2],g=s[r+3];if(u!==g||o!==d||l!==h||c!==f){let S=o*d+l*h+c*f+u*g;if(S<0)d=-d,h=-h,f=-f,g=-g,S=-S;let p=1-a;if(S<.9995){let m=Math.acos(S),T=Math.sin(m);p=Math.sin(p*m)/T,a=Math.sin(a*m)/T,o=o*p+d*a,l=l*p+h*a,c=c*p+f*a,u=u*p+g*a}else{o=o*p+d*a,l=l*p+h*a,c=c*p+f*a,u=u*p+g*a;let m=1/Math.sqrt(o*o+l*l+c*c+u*u);o*=m,l*=m,c*=m,u*=m}}t[e]=o,t[e+1]=l,t[e+2]=c,t[e+3]=u}static multiplyQuaternionsFlat(t,e,n,i,s,r){let a=n[i],o=n[i+1],l=n[i+2],c=n[i+3],u=s[r],d=s[r+1],h=s[r+2],f=s[r+3];return t[e]=a*f+c*u+o*h-l*d,t[e+1]=o*f+c*d+l*u-a*h,t[e+2]=l*f+c*h+a*d-o*u,t[e+3]=c*f-a*u-o*d-l*h,t}get x(){return this._x}set x(t){this._x=t,this._onChangeCallback()}get y(){return this._y}set y(t){this._y=t,this._onChangeCallback()}get z(){return this._z}set z(t){this._z=t,this._onChangeCallback()}get w(){return this._w}set w(t){this._w=t,this._onChangeCallback()}set(t,e,n,i){return this._x=t,this._y=e,this._z=n,this._w=i,this._onChangeCallback(),this}clone(){return new this.constructor(this._x,this._y,this._z,this._w)}copy(t){return this._x=t.x,this._y=t.y,this._z=t.z,this._w=t.w,this._onChangeCallback(),this}setFromEuler(t,e=!0){let{_x:n,_y:i,_z:s,_order:r}=t,{cos:a,sin:o}=Math,l=a(n/2),c=a(i/2),u=a(s/2),d=o(n/2),h=o(i/2),f=o(s/2);switch(r){case"XYZ":this._x=d*c*u+l*h*f,this._y=l*h*u-d*c*f,this._z=l*c*f+d*h*u,this._w=l*c*u-d*h*f;break;case"YXZ":this._x=d*c*u+l*h*f,this._y=l*h*u-d*c*f,this._z=l*c*f-d*h*u,this._w=l*c*u+d*h*f;break;case"ZXY":this._x=d*c*u-l*h*f,this._y=l*h*u+d*c*f,this._z=l*c*f+d*h*u,this._w=l*c*u-d*h*f;break;case"ZYX":this._x=d*c*u-l*h*f,this._y=l*h*u+d*c*f,this._z=l*c*f-d*h*u,this._w=l*c*u+d*h*f;break;case"YZX":this._x=d*c*u+l*h*f,this._y=l*h*u+d*c*f,this._z=l*c*f-d*h*u,this._w=l*c*u-d*h*f;break;case"XZY":this._x=d*c*u-l*h*f,this._y=l*h*u-d*c*f,this._z=l*c*f+d*h*u,this._w=l*c*u+d*h*f;break;default:te("Quaternion: .setFromEuler() encountered an unknown order: "+r)}if(e===!0)this._onChangeCallback();return this}setFromAxisAngle(t,e){let n=e/2,i=Math.sin(n);return this._x=t.x*i,this._y=t.y*i,this._z=t.z*i,this._w=Math.cos(n),this._onChangeCallback(),this}setFromRotationMatrix(t){let e=t.elements,n=e[0],i=e[4],s=e[8],r=e[1],a=e[5],o=e[9],l=e[2],c=e[6],u=e[10],d=n+a+u;if(d>0){let h=.5/Math.sqrt(d+1);this._w=.25/h,this._x=(c-o)*h,this._y=(s-l)*h,this._z=(r-i)*h}else if(n>a&&n>u){let h=2*Math.sqrt(1+n-a-u);this._w=(c-o)/h,this._x=.25*h,this._y=(i+r)/h,this._z=(s+l)/h}else if(a>u){let h=2*Math.sqrt(1+a-n-u);this._w=(s-l)/h,this._x=(i+r)/h,this._y=.25*h,this._z=(o+c)/h}else{let h=2*Math.sqrt(1+u-n-a);this._w=(r-i)/h,this._x=(s+l)/h,this._y=(o+c)/h,this._z=.25*h}return this._onChangeCallback(),this}setFromUnitVectors(t,e){let n=t.dot(e)+1;if(n<1e-8)if(n=0,Math.abs(t.x)>Math.abs(t.z))this._x=-t.y,this._y=t.x,this._z=0,this._w=n;else this._x=0,this._y=-t.z,this._z=t.y,this._w=n;else this._x=t.y*e.z-t.z*e.y,this._y=t.z*e.x-t.x*e.z,this._z=t.x*e.y-t.y*e.x,this._w=n;return this.normalize()}angleTo(t){return 2*Math.acos(Math.abs(_e(this.dot(t),-1,1)))}rotateTowards(t,e){let n=this.angleTo(t);if(n===0)return this;let i=Math.min(1,e/n);return this.slerp(t,i),this}identity(){return this.set(0,0,0,1)}invert(){return this.conjugate()}conjugate(){return this._x*=-1,this._y*=-1,this._z*=-1,this._onChangeCallback(),this}dot(t){return this._x*t._x+this._y*t._y+this._z*t._z+this._w*t._w}lengthSq(){return this._x*this._x+this._y*this._y+this._z*this._z+this._w*this._w}length(){return Math.sqrt(this._x*this._x+this._y*this._y+this._z*this._z+this._w*this._w)}normalize(){let t=this.length();if(t===0)this._x=0,this._y=0,this._z=0,this._w=1;else t=1/t,this._x=this._x*t,this._y=this._y*t,this._z=this._z*t,this._w=this._w*t;return this._onChangeCallback(),this}multiply(t){return this.multiplyQuaternions(this,t)}premultiply(t){return this.multiplyQuaternions(t,this)}multiplyQuaternions(t,e){let{_x:n,_y:i,_z:s,_w:r}=t,{_x:a,_y:o,_z:l,_w:c}=e;return this._x=n*c+r*a+i*l-s*o,this._y=i*c+r*o+s*a-n*l,this._z=s*c+r*l+n*o-i*a,this._w=r*c-n*a-i*o-s*l,this._onChangeCallback(),this}slerp(t,e){let{_x:n,_y:i,_z:s,_w:r}=t,a=this.dot(t);if(a<0)n=-n,i=-i,s=-s,r=-r,a=-a;let o=1-e;if(a<.9995){let l=Math.acos(a),c=Math.sin(l);o=Math.sin(o*l)/c,e=Math.sin(e*l)/c,this._x=this._x*o+n*e,this._y=this._y*o+i*e,this._z=this._z*o+s*e,this._w=this._w*o+r*e,this._onChangeCallback()}else this._x=this._x*o+n*e,this._y=this._y*o+i*e,this._z=this._z*o+s*e,this._w=this._w*o+r*e,this.normalize();return this}slerpQuaternions(t,e,n){return this.copy(t).slerp(e,n)}random(){let t=2*Math.PI*Math.random(),e=2*Math.PI*Math.random(),n=Math.random(),i=Math.sqrt(1-n),s=Math.sqrt(n);return this.set(i*Math.sin(t),i*Math.cos(t),s*Math.sin(e),s*Math.cos(e))}equals(t){return t._x===this._x&&t._y===this._y&&t._z===this._z&&t._w===this._w}fromArray(t,e=0){return this._x=t[e],this._y=t[e+1],this._z=t[e+2],this._w=t[e+3],this._onChangeCallback(),this}toArray(t=[],e=0){return t[e]=this._x,t[e+1]=this._y,t[e+2]=this._z,t[e+3]=this._w,t}fromBufferAttribute(t,e){return this._x=t.getX(e),this._y=t.getY(e),this._z=t.getZ(e),this._w=t.getW(e),this._onChangeCallback(),this}toJSON(){return this.toArray()}_onChange(t){return this._onChangeCallback=t,this}_onChangeCallback(){}*[Symbol.iterator](){yield this._x,yield this._y,yield this._z,yield this._w}}class B{static{this.prototype.isVector3=!0}constructor(t=0,e=0,n=0){this.x=t,this.y=e,this.z=n}set(t,e,n){if(n===void 0)n=this.z;return this.x=t,this.y=e,this.z=n,this}setScalar(t){return this.x=t,this.y=t,this.z=t,this}setX(t){return this.x=t,this}setY(t){return this.y=t,this}setZ(t){return this.z=t,this}setComponent(t,e){switch(t){case 0:this.x=e;break;case 1:this.y=e;break;case 2:this.z=e;break;default:throw Error("THREE.Vector3: index is out of range: "+t)}return this}getComponent(t){switch(t){case 0:return this.x;case 1:return this.y;case 2:return this.z;default:throw Error("THREE.Vector3: index is out of range: "+t)}}clone(){return new this.constructor(this.x,this.y,this.z)}copy(t){return this.x=t.x,this.y=t.y,this.z=t.z,this}add(t){return this.x+=t.x,this.y+=t.y,this.z+=t.z,this}addScalar(t){return this.x+=t,this.y+=t,this.z+=t,this}addVectors(t,e){return this.x=t.x+e.x,this.y=t.y+e.y,this.z=t.z+e.z,this}addScaledVector(t,e){return this.x+=t.x*e,this.y+=t.y*e,this.z+=t.z*e,this}sub(t){return this.x-=t.x,this.y-=t.y,this.z-=t.z,this}subScalar(t){return this.x-=t,this.y-=t,this.z-=t,this}subVectors(t,e){return this.x=t.x-e.x,this.y=t.y-e.y,this.z=t.z-e.z,this}multiply(t){return this.x*=t.x,this.y*=t.y,this.z*=t.z,this}multiplyScalar(t){return this.x*=t,this.y*=t,this.z*=t,this}multiplyVectors(t,e){return this.x=t.x*e.x,this.y=t.y*e.y,this.z=t.z*e.z,this}applyEuler(t){return this.applyQuaternion(Sh.setFromEuler(t))}applyAxisAngle(t,e){return this.applyQuaternion(Sh.setFromAxisAngle(t,e))}applyMatrix3(t){let e=this.x,n=this.y,i=this.z,s=t.elements;return this.x=s[0]*e+s[3]*n+s[6]*i,this.y=s[1]*e+s[4]*n+s[7]*i,this.z=s[2]*e+s[5]*n+s[8]*i,this}applyNormalMatrix(t){return this.applyMatrix3(t).normalize()}applyMatrix4(t){let e=this.x,n=this.y,i=this.z,s=t.elements,r=1/(s[3]*e+s[7]*n+s[11]*i+s[15]);return this.x=(s[0]*e+s[4]*n+s[8]*i+s[12])*r,this.y=(s[1]*e+s[5]*n+s[9]*i+s[13])*r,this.z=(s[2]*e+s[6]*n+s[10]*i+s[14])*r,this}applyQuaternion(t){let e=this.x,n=this.y,i=this.z,{x:s,y:r,z:a,w:o}=t,l=2*(r*i-a*n),c=2*(a*e-s*i),u=2*(s*n-r*e);return this.x=e+o*l+r*u-a*c,this.y=n+o*c+a*l-s*u,this.z=i+o*u+s*c-r*l,this}project(t){return this.applyMatrix4(t.matrixWorldInverse).applyMatrix4(t.projectionMatrix)}unproject(t){return this.applyMatrix4(t.projectionMatrixInverse).applyMatrix4(t.matrixWorld)}transformDirection(t){let e=this.x,n=this.y,i=this.z,s=t.elements;return this.x=s[0]*e+s[4]*n+s[8]*i,this.y=s[1]*e+s[5]*n+s[9]*i,this.z=s[2]*e+s[6]*n+s[10]*i,this.normalize()}divide(t){return this.x/=t.x,this.y/=t.y,this.z/=t.z,this}divideScalar(t){return this.multiplyScalar(1/t)}min(t){return this.x=Math.min(this.x,t.x),this.y=Math.min(this.y,t.y),this.z=Math.min(this.z,t.z),this}max(t){return this.x=Math.max(this.x,t.x),this.y=Math.max(this.y,t.y),this.z=Math.max(this.z,t.z),this}clamp(t,e){return this.x=_e(this.x,t.x,e.x),this.y=_e(this.y,t.y,e.y),this.z=_e(this.z,t.z,e.z),this}clampScalar(t,e){return this.x=_e(this.x,t,e),this.y=_e(this.y,t,e),this.z=_e(this.z,t,e),this}clampLength(t,e){let n=this.length();return this.divideScalar(n||1).multiplyScalar(_e(n,t,e))}floor(){return this.x=Math.floor(this.x),this.y=Math.floor(this.y),this.z=Math.floor(this.z),this}ceil(){return this.x=Math.ceil(this.x),this.y=Math.ceil(this.y),this.z=Math.ceil(this.z),this}round(){return this.x=Math.round(this.x),this.y=Math.round(this.y),this.z=Math.round(this.z),this}roundToZero(){return this.x=Math.trunc(this.x),this.y=Math.trunc(this.y),this.z=Math.trunc(this.z),this}negate(){return this.x=-this.x,this.y=-this.y,this.z=-this.z,this}dot(t){return this.x*t.x+this.y*t.y+this.z*t.z}lengthSq(){return this.x*this.x+this.y*this.y+this.z*this.z}length(){return Math.sqrt(this.x*this.x+this.y*this.y+this.z*this.z)}manhattanLength(){return Math.abs(this.x)+Math.abs(this.y)+Math.abs(this.z)}normalize(){return this.divideScalar(this.length()||1)}setLength(t){return this.normalize().multiplyScalar(t)}lerp(t,e){return this.x+=(t.x-this.x)*e,this.y+=(t.y-this.y)*e,this.z+=(t.z-this.z)*e,this}lerpVectors(t,e,n){return this.x=t.x+(e.x-t.x)*n,this.y=t.y+(e.y-t.y)*n,this.z=t.z+(e.z-t.z)*n,this}cross(t){return this.crossVectors(this,t)}crossVectors(t,e){let{x:n,y:i,z:s}=t,{x:r,y:a,z:o}=e;return this.x=i*o-s*a,this.y=s*r-n*o,this.z=n*a-i*r,this}projectOnVector(t){let e=t.lengthSq();if(e===0)return this.set(0,0,0);let n=t.dot(this)/e;return this.copy(t).multiplyScalar(n)}projectOnPlane(t){return Do.copy(this).projectOnVector(t),this.sub(Do)}reflect(t){return this.sub(Do.copy(t).multiplyScalar(2*this.dot(t)))}angleTo(t){let e=Math.sqrt(this.lengthSq()*t.lengthSq());if(e===0)return Math.PI/2;let n=this.dot(t)/e;return Math.acos(_e(n,-1,1))}distanceTo(t){return Math.sqrt(this.distanceToSquared(t))}distanceToSquared(t){let e=this.x-t.x,n=this.y-t.y,i=this.z-t.z;return e*e+n*n+i*i}manhattanDistanceTo(t){return Math.abs(this.x-t.x)+Math.abs(this.y-t.y)+Math.abs(this.z-t.z)}setFromSpherical(t){return this.setFromSphericalCoords(t.radius,t.phi,t.theta)}setFromSphericalCoords(t,e,n){let i=Math.sin(e)*t;return this.x=i*Math.sin(n),this.y=Math.cos(e)*t,this.z=i*Math.cos(n),this}setFromCylindrical(t){return this.setFromCylindricalCoords(t.radius,t.theta,t.y)}setFromCylindricalCoords(t,e,n){return this.x=t*Math.sin(e),this.y=n,this.z=t*Math.cos(e),this}setFromMatrixPosition(t){let e=t.elements;return this.x=e[12],this.y=e[13],this.z=e[14],this}setFromMatrixScale(t){let e=this.setFromMatrixColumn(t,0).length(),n=this.setFromMatrixColumn(t,1).length(),i=this.setFromMatrixColumn(t,2).length();return this.x=e,this.y=n,this.z=i,this}setFromMatrixColumn(t,e){return this.fromArray(t.elements,e*4)}setFromMatrix3Column(t,e){return this.fromArray(t.elements,e*3)}setFromEuler(t){return this.x=t._x,this.y=t._y,this.z=t._z,this}setFromColor(t){return this.x=t.r,this.y=t.g,this.z=t.b,this}equals(t){return t.x===this.x&&t.y===this.y&&t.z===this.z}fromArray(t,e=0){return this.x=t[e],this.y=t[e+1],this.z=t[e+2],this}toArray(t=[],e=0){return t[e]=this.x,t[e+1]=this.y,t[e+2]=this.z,t}fromBufferAttribute(t,e){return this.x=t.getX(e),this.y=t.getY(e),this.z=t.getZ(e),this}random(){return this.x=Math.random(),this.y=Math.random(),this.z=Math.random(),this}randomDirection(){let t=Math.random()*Math.PI*2,e=Math.random()*2-1,n=Math.sqrt(1-e*e);return this.x=n*Math.cos(t),this.y=e,this.z=n*Math.sin(t),this}*[Symbol.iterator](){yield this.x,yield this.y,yield this.z}}var Do=new B,Sh=new Ke;class oe{static{this.prototype.isMatrix3=!0}constructor(t,e,n,i,s,r,a,o,l){if(this.elements=[1,0,0,0,1,0,0,0,1],t!==void 0)this.set(t,e,n,i,s,r,a,o,l)}set(t,e,n,i,s,r,a,o,l){let c=this.elements;return c[0]=t,c[1]=i,c[2]=a,c[3]=e,c[4]=s,c[5]=o,c[6]=n,c[7]=r,c[8]=l,this}identity(){return this.set(1,0,0,0,1,0,0,0,1),this}copy(t){let e=this.elements,n=t.elements;return e[0]=n[0],e[1]=n[1],e[2]=n[2],e[3]=n[3],e[4]=n[4],e[5]=n[5],e[6]=n[6],e[7]=n[7],e[8]=n[8],this}extractBasis(t,e,n){return t.setFromMatrix3Column(this,0),e.setFromMatrix3Column(this,1),n.setFromMatrix3Column(this,2),this}setFromMatrix4(t){let e=t.elements;return this.set(e[0],e[4],e[8],e[1],e[5],e[9],e[2],e[6],e[10]),this}multiply(t){return this.multiplyMatrices(this,t)}premultiply(t){return this.multiplyMatrices(t,this)}multiplyMatrices(t,e){let n=t.elements,i=e.elements,s=this.elements,r=n[0],a=n[3],o=n[6],l=n[1],c=n[4],u=n[7],d=n[2],h=n[5],f=n[8],g=i[0],S=i[3],p=i[6],m=i[1],T=i[4],w=i[7],b=i[2],C=i[5],D=i[8];return s[0]=r*g+a*m+o*b,s[3]=r*S+a*T+o*C,s[6]=r*p+a*w+o*D,s[1]=l*g+c*m+u*b,s[4]=l*S+c*T+u*C,s[7]=l*p+c*w+u*D,s[2]=d*g+h*m+f*b,s[5]=d*S+h*T+f*C,s[8]=d*p+h*w+f*D,this}multiplyScalar(t){let e=this.elements;return e[0]*=t,e[3]*=t,e[6]*=t,e[1]*=t,e[4]*=t,e[7]*=t,e[2]*=t,e[5]*=t,e[8]*=t,this}determinant(){let t=this.elements,e=t[0],n=t[1],i=t[2],s=t[3],r=t[4],a=t[5],o=t[6],l=t[7],c=t[8];return e*r*c-e*a*l-n*s*c+n*a*o+i*s*l-i*r*o}invert(){let t=this.elements,e=t[0],n=t[1],i=t[2],s=t[3],r=t[4],a=t[5],o=t[6],l=t[7],c=t[8],u=c*r-a*l,d=a*o-c*s,h=l*s-r*o,f=e*u+n*d+i*h;if(f===0)return this.set(0,0,0,0,0,0,0,0,0);let g=1/f;return t[0]=u*g,t[1]=(i*l-c*n)*g,t[2]=(a*n-i*r)*g,t[3]=d*g,t[4]=(c*e-i*o)*g,t[5]=(i*s-a*e)*g,t[6]=h*g,t[7]=(n*o-l*e)*g,t[8]=(r*e-n*s)*g,this}transpose(){let t,e=this.elements;return t=e[1],e[1]=e[3],e[3]=t,t=e[2],e[2]=e[6],e[6]=t,t=e[5],e[5]=e[7],e[7]=t,this}getNormalMatrix(t){return this.setFromMatrix4(t).invert().transpose()}transposeIntoArray(t){let e=this.elements;return t[0]=e[0],t[1]=e[3],t[2]=e[6],t[3]=e[1],t[4]=e[4],t[5]=e[7],t[6]=e[2],t[7]=e[5],t[8]=e[8],this}setUvTransform(t,e,n,i,s,r,a){let o=Math.cos(s),l=Math.sin(s);return this.set(n*o,n*l,-n*(o*r+l*a)+r+t,-i*l,i*o,-i*(-l*r+o*a)+a+e,0,0,1),this}scale(t,e){return es("Matrix3: .scale() is deprecated. Use .makeScale() instead."),this.premultiply(Uo.makeScale(t,e)),this}rotate(t){return es("Matrix3: .rotate() is deprecated. Use .makeRotation() instead."),this.premultiply(Uo.makeRotation(-t)),this}translate(t,e){return es("Matrix3: .translate() is deprecated. Use .makeTranslation() instead."),this.premultiply(Uo.makeTranslation(t,e)),this}makeTranslation(t,e){if(t.isVector2)this.set(1,0,t.x,0,1,t.y,0,0,1);else this.set(1,0,t,0,1,e,0,0,1);return this}makeRotation(t){let e=Math.cos(t),n=Math.sin(t);return this.set(e,-n,0,n,e,0,0,0,1),this}makeScale(t,e){return this.set(t,0,0,0,e,0,0,0,1),this}equals(t){let e=this.elements,n=t.elements;for(let i=0;i<9;i++)if(e[i]!==n[i])return!1;return!0}fromArray(t,e=0){for(let n=0;n<9;n++)this.elements[n]=t[n+e];return this}toArray(t=[],e=0){let n=this.elements;return t[e]=n[0],t[e+1]=n[1],t[e+2]=n[2],t[e+3]=n[3],t[e+4]=n[4],t[e+5]=n[5],t[e+6]=n[6],t[e+7]=n[7],t[e+8]=n[8],t}clone(){return new this.constructor().fromArray(this.elements)}}var Uo=new oe,bh=new oe().set(.4123908,.3575843,.1804808,.212639,.7151687,.0721923,.0193308,.1191948,.9505322),Eh=new oe().set(3.2409699,-1.5373832,-.4986108,-.9692436,1.8759675,.0415551,.0556301,-.203977,1.0569715);function Qf(){let t={enabled:!0,workingColorSpace:"srgb-linear",spaces:{},convert:function(s,r,a){if(this.enabled===!1||r===a||!r||!a)return s;if(this.spaces[r].transfer==="srgb")s.r=wi(s.r),s.g=wi(s.g),s.b=wi(s.b);if(this.spaces[r].primaries!==this.spaces[a].primaries)s.applyMatrix3(this.spaces[r].toXYZ),s.applyMatrix3(this.spaces[a].fromXYZ);if(this.spaces[a].transfer==="srgb")s.r=Os(s.r),s.g=Os(s.g),s.b=Os(s.b);return s},workingToColorSpace:function(s,r){return this.convert(s,this.workingColorSpace,r)},colorSpaceToWorking:function(s,r){return this.convert(s,r,this.workingColorSpace)},getPrimaries:function(s){return this.spaces[s].primaries},getTransfer:function(s){if(s==="")return"linear";return this.spaces[s].transfer},getToneMappingMode:function(s){return this.spaces[s].outputColorSpaceConfig.toneMappingMode||"standard"},getLuminanceCoefficients:function(s,r=this.workingColorSpace){return s.fromArray(this.spaces[r].luminanceCoefficients)},define:function(s){Object.assign(this.spaces,s)},_getMatrix:function(s,r,a){return s.copy(this.spaces[a].fromXYZ).multiply(this.spaces[r].toXYZ)},_getDrawingBufferColorSpace:function(s){return this.spaces[s].outputColorSpaceConfig.drawingBufferColorSpace},_getUnpackColorSpace:function(s=this.workingColorSpace){return this.spaces[s].workingColorSpaceConfig.unpackColorSpace}},e=[.64,.33,.3,.6,.15,.06],n=[.2126,.7152,.0722],i=[.3127,.329];return t.define({["srgb-linear"]:{primaries:e,whitePoint:i,transfer:"linear",toXYZ:bh,fromXYZ:Eh,luminanceCoefficients:n,workingColorSpaceConfig:{unpackColorSpace:"srgb"},outputColorSpaceConfig:{drawingBufferColorSpace:"srgb"}},["srgb"]:{primaries:e,whitePoint:i,transfer:"srgb",toXYZ:bh,fromXYZ:Eh,luminanceCoefficients:n,outputColorSpaceConfig:{drawingBufferColorSpace:"srgb"}}}),t}var Se=Qf();function wi(t){return t<.04045?t*.0773993808:Math.pow(t*.9478672986+.0521327014,2.4)}function Os(t){return t<.0031308?t*12.92:1.055*Math.pow(t,.41666)-.055}var Ss;class hc{static getDataURL(t,e="image/png"){if(/^data:/i.test(t.src))return t.src;if(typeof HTMLCanvasElement>"u")return t.src;let n;if(t instanceof HTMLCanvasElement)n=t;else{if(Ss===void 0)Ss=mr("canvas");Ss.width=t.width,Ss.height=t.height;let i=Ss.getContext("2d");if(t instanceof ImageData)i.putImageData(t,0,0);else i.drawImage(t,0,0,t.width,t.height);n=Ss}return n.toDataURL(e)}static sRGBToLinear(t){if(typeof HTMLImageElement<"u"&&t instanceof HTMLImageElement||typeof HTMLCanvasElement<"u"&&t instanceof HTMLCanvasElement||typeof ImageBitmap<"u"&&t instanceof ImageBitmap){let e=mr("canvas");e.width=t.width,e.height=t.height;let n=e.getContext("2d");n.drawImage(t,0,0,t.width,t.height);let i=n.getImageData(0,0,t.width,t.height),s=i.data;for(let r=0;r<s.length;r++)s[r]=wi(s[r]/255)*255;return n.putImageData(i,0,0),e}else if(t.data){let e=t.data.slice(0);for(let n=0;n<e.length;n++)if(e instanceof Uint8Array||e instanceof Uint8ClampedArray)e[n]=Math.floor(wi(e[n]/255)*255);else e[n]=wi(e[n]);return{data:e,width:t.width,height:t.height}}else return te("ImageUtils.sRGBToLinear(): Unsupported image type. No color space conversion applied."),t}}var jf=0;class Tr{constructor(t=null){this.isTextureSource=!0,Object.defineProperty(this,"id",{value:jf++}),this.uuid=Ys(),this.data=t,this.dataReady=!0,this.version=0}getSize(t){let e=this.data;if(typeof HTMLVideoElement<"u"&&e instanceof HTMLVideoElement)t.set(e.videoWidth,e.videoHeight,0);else if(typeof VideoFrame<"u"&&e instanceof VideoFrame)t.set(e.displayWidth,e.displayHeight,0);else if(e!==null)t.set(e.width||0,e.height||0,e.depth||0);else t.set(0,0,0);return t}set needsUpdate(t){if(t===!0)this.version++}toJSON(t){let e=t===void 0||typeof t==="string";if(!e&&t.images[this.uuid]!==void 0)return t.images[this.uuid];let n={uuid:this.uuid,url:""},i=this.data;if(i!==null){let s;if(Array.isArray(i)){s=[];for(let r=0,a=i.length;r<a;r++)if(i[r].isDataTexture)s.push(Fo(i[r].image));else s.push(Fo(i[r]))}else s=Fo(i);n.url=s}if(!e)t.images[this.uuid]=n;return n}}function Fo(t){if(typeof HTMLImageElement<"u"&&t instanceof HTMLImageElement||typeof HTMLCanvasElement<"u"&&t instanceof HTMLCanvasElement||typeof ImageBitmap<"u"&&t instanceof ImageBitmap)return hc.getDataURL(t);else if(t.data)return{data:Array.from(t.data),width:t.width,height:t.height,type:t.data.constructor.name};else return te("Texture: Unable to serialize Texture."),{}}var tp=0,Oo=new B;class fn extends Ci{constructor(t=fn.DEFAULT_IMAGE,e=fn.DEFAULT_MAPPING,n=1001,i=1001,s=1006,r=1008,a=1023,o=1009,l=fn.DEFAULT_ANISOTROPY,c=""){super(),this.isTexture=!0,Object.defineProperty(this,"id",{value:tp++}),this.uuid=Ys(),this.name="",this.source=new Tr(t),this.mipmaps=[],this.mapping=e,this.channel=0,this.wrapS=n,this.wrapT=i,this.magFilter=s,this.minFilter=r,this.anisotropy=l,this.format=a,this.internalFormat=null,this.type=o,this.offset=new bt(0,0),this.repeat=new bt(1,1),this.center=new bt(0,0),this.rotation=0,this.matrixAutoUpdate=!0,this.matrix=new oe,this.generateMipmaps=!0,this.mipmapsAutoUpdate=!0,this.premultiplyAlpha=!1,this.flipY=!0,this.unpackAlignment=4,this.colorSpace=c,this.userData={},this.updateRanges=[],this.version=0,this.onUpdate=null,this.renderTarget=null,this.isRenderTargetTexture=!1,this.isArrayTexture=t&&t.depth&&t.depth>1?!0:!1,this.pmremVersion=0,this.isPMREMTexture=!1,this.normalized=!1}get width(){return this.source.getSize(Oo).x}get height(){return this.source.getSize(Oo).y}get depth(){return this.source.getSize(Oo).z}get image(){return this.source.data}set image(t){this.source.data=t}updateMatrix(){this.matrix.setUvTransform(this.offset.x,this.offset.y,this.repeat.x,this.repeat.y,this.rotation,this.center.x,this.center.y)}addUpdateRange(t,e){this.updateRanges.push({start:t,count:e})}clearUpdateRanges(){this.updateRanges.length=0}clone(){return new this.constructor().copy(this)}copy(t){return this.name=t.name,this.source=t.source,this.mipmaps=t.mipmaps.slice(0),this.mapping=t.mapping,this.channel=t.channel,this.wrapS=t.wrapS,this.wrapT=t.wrapT,this.magFilter=t.magFilter,this.minFilter=t.minFilter,this.anisotropy=t.anisotropy,this.format=t.format,this.internalFormat=t.internalFormat,this.type=t.type,this.normalized=t.normalized,this.offset.copy(t.offset),this.repeat.copy(t.repeat),this.center.copy(t.center),this.rotation=t.rotation,this.matrixAutoUpdate=t.matrixAutoUpdate,this.matrix.copy(t.matrix),this.generateMipmaps=t.generateMipmaps,this.mipmapsAutoUpdate=t.mipmapsAutoUpdate,this.premultiplyAlpha=t.premultiplyAlpha,this.flipY=t.flipY,this.unpackAlignment=t.unpackAlignment,this.colorSpace=t.colorSpace,this.renderTarget=t.renderTarget,this.isRenderTargetTexture=t.isRenderTargetTexture,this.isPMREMTexture=t.isPMREMTexture,this.isArrayTexture=t.isArrayTexture,this.userData=JSON.parse(JSON.stringify(t.userData)),this.needsUpdate=!0,this}setValues(t){for(let e in t){let n=t[e];if(n===void 0){te(`Texture.setValues(): parameter '${e}' has value of undefined.`);continue}let i=this[e];if(i===void 0){te(`Texture.setValues(): property '${e}' does not exist.`);continue}if(i&&n&&(i.isVector2&&n.isVector2))i.copy(n);else if(i&&n&&(i.isVector3&&n.isVector3))i.copy(n);else if(i&&n&&(i.isMatrix3&&n.isMatrix3))i.copy(n);else this[e]=n}}toJSON(t){let e=t===void 0||typeof t==="string";if(!e&&t.textures[this.uuid]!==void 0)return t.textures[this.uuid];let n={metadata:{version:4.7,type:"Texture",generator:"Texture.toJSON"},uuid:this.uuid,name:this.name,image:this.source.toJSON(t).uuid,mapping:this.mapping,channel:this.channel,repeat:[this.repeat.x,this.repeat.y],offset:[this.offset.x,this.offset.y],center:[this.center.x,this.center.y],rotation:this.rotation,wrap:[this.wrapS,this.wrapT],format:this.format,internalFormat:this.internalFormat,type:this.type,normalized:this.normalized,colorSpace:this.colorSpace,minFilter:this.minFilter,magFilter:this.magFilter,anisotropy:this.anisotropy,flipY:this.flipY,generateMipmaps:this.generateMipmaps,mipmapsAutoUpdate:this.mipmapsAutoUpdate,premultiplyAlpha:this.premultiplyAlpha,unpackAlignment:this.unpackAlignment};if(Object.keys(this.userData).length>0)n.userData=this.userData;if(!e)t.textures[this.uuid]=n;return n}dispose(){this.dispatchEvent({type:"dispose"})}transformUv(t){if(this.mapping!==300)return t;if(t.applyMatrix3(this.matrix),t.x<0||t.x>1)switch(this.wrapS){case 1e3:t.x=t.x-Math.floor(t.x);break;case 1001:t.x=t.x<0?0:1;break;case 1002:if(Math.abs(Math.floor(t.x)%2)===1)t.x=Math.ceil(t.x)-t.x;else t.x=t.x-Math.floor(t.x);break}if(t.y<0||t.y>1)switch(this.wrapT){case 1e3:t.y=t.y-Math.floor(t.y);break;case 1001:t.y=t.y<0?0:1;break;case 1002:if(Math.abs(Math.floor(t.y)%2)===1)t.y=Math.ceil(t.y)-t.y;else t.y=t.y-Math.floor(t.y);break}if(this.flipY)t.y=1-t.y;return t}set needsUpdate(t){if(t===!0)this.version++,this.source.needsUpdate=!0}set needsPMREMUpdate(t){if(t===!0)this.pmremVersion++}}fn.DEFAULT_IMAGE=null;fn.DEFAULT_MAPPING=300;fn.DEFAULT_ANISOTROPY=1;class Ye{static{this.prototype.isVector4=!0}constructor(t=0,e=0,n=0,i=1){this.x=t,this.y=e,this.z=n,this.w=i}get width(){return this.z}set width(t){this.z=t}get height(){return this.w}set height(t){this.w=t}set(t,e,n,i){return this.x=t,this.y=e,this.z=n,this.w=i,this}setScalar(t){return this.x=t,this.y=t,this.z=t,this.w=t,this}setX(t){return this.x=t,this}setY(t){return this.y=t,this}setZ(t){return this.z=t,this}setW(t){return this.w=t,this}setComponent(t,e){switch(t){case 0:this.x=e;break;case 1:this.y=e;break;case 2:this.z=e;break;case 3:this.w=e;break;default:throw Error("THREE.Vector4: index is out of range: "+t)}return this}getComponent(t){switch(t){case 0:return this.x;case 1:return this.y;case 2:return this.z;case 3:return this.w;default:throw Error("THREE.Vector4: index is out of range: "+t)}}clone(){return new this.constructor(this.x,this.y,this.z,this.w)}copy(t){return this.x=t.x,this.y=t.y,this.z=t.z,this.w=t.w!==void 0?t.w:1,this}add(t){return this.x+=t.x,this.y+=t.y,this.z+=t.z,this.w+=t.w,this}addScalar(t){return this.x+=t,this.y+=t,this.z+=t,this.w+=t,this}addVectors(t,e){return this.x=t.x+e.x,this.y=t.y+e.y,this.z=t.z+e.z,this.w=t.w+e.w,this}addScaledVector(t,e){return this.x+=t.x*e,this.y+=t.y*e,this.z+=t.z*e,this.w+=t.w*e,this}sub(t){return this.x-=t.x,this.y-=t.y,this.z-=t.z,this.w-=t.w,this}subScalar(t){return this.x-=t,this.y-=t,this.z-=t,this.w-=t,this}subVectors(t,e){return this.x=t.x-e.x,this.y=t.y-e.y,this.z=t.z-e.z,this.w=t.w-e.w,this}multiply(t){return this.x*=t.x,this.y*=t.y,this.z*=t.z,this.w*=t.w,this}multiplyScalar(t){return this.x*=t,this.y*=t,this.z*=t,this.w*=t,this}applyMatrix4(t){let e=this.x,n=this.y,i=this.z,s=this.w,r=t.elements;return this.x=r[0]*e+r[4]*n+r[8]*i+r[12]*s,this.y=r[1]*e+r[5]*n+r[9]*i+r[13]*s,this.z=r[2]*e+r[6]*n+r[10]*i+r[14]*s,this.w=r[3]*e+r[7]*n+r[11]*i+r[15]*s,this}divide(t){return this.x/=t.x,this.y/=t.y,this.z/=t.z,this.w/=t.w,this}divideScalar(t){return this.multiplyScalar(1/t)}setAxisAngleFromQuaternion(t){this.w=2*Math.acos(t.w);let e=Math.sqrt(1-t.w*t.w);if(e<1e-4)this.x=1,this.y=0,this.z=0;else this.x=t.x/e,this.y=t.y/e,this.z=t.z/e;return this}setAxisAngleFromRotationMatrix(t){let e,n,i,s,r=.01,a=.1,o=t.elements,l=o[0],c=o[4],u=o[8],d=o[1],h=o[5],f=o[9],g=o[2],S=o[6],p=o[10];if(Math.abs(c-d)<.01&&Math.abs(u-g)<.01&&Math.abs(f-S)<.01){if(Math.abs(c+d)<.1&&Math.abs(u+g)<.1&&Math.abs(f+S)<.1&&Math.abs(l+h+p-3)<.1)return this.set(1,0,0,0),this;e=Math.PI;let T=(l+1)/2,w=(h+1)/2,b=(p+1)/2,C=(c+d)/4,D=(u+g)/4,_=(f+S)/4;if(T>w&&T>b)if(T<.01)n=0,i=.707106781,s=.707106781;else n=Math.sqrt(T),i=C/n,s=D/n;else if(w>b)if(w<.01)n=.707106781,i=0,s=.707106781;else i=Math.sqrt(w),n=C/i,s=_/i;else if(b<.01)n=.707106781,i=.707106781,s=0;else s=Math.sqrt(b),n=D/s,i=_/s;return this.set(n,i,s,e),this}let m=Math.sqrt((S-f)*(S-f)+(u-g)*(u-g)+(d-c)*(d-c));if(Math.abs(m)<.001)m=1;return this.x=(S-f)/m,this.y=(u-g)/m,this.z=(d-c)/m,this.w=Math.acos((l+h+p-1)/2),this}setFromMatrixPosition(t){let e=t.elements;return this.x=e[12],this.y=e[13],this.z=e[14],this.w=e[15],this}min(t){return this.x=Math.min(this.x,t.x),this.y=Math.min(this.y,t.y),this.z=Math.min(this.z,t.z),this.w=Math.min(this.w,t.w),this}max(t){return this.x=Math.max(this.x,t.x),this.y=Math.max(this.y,t.y),this.z=Math.max(this.z,t.z),this.w=Math.max(this.w,t.w),this}clamp(t,e){return this.x=_e(this.x,t.x,e.x),this.y=_e(this.y,t.y,e.y),this.z=_e(this.z,t.z,e.z),this.w=_e(this.w,t.w,e.w),this}clampScalar(t,e){return this.x=_e(this.x,t,e),this.y=_e(this.y,t,e),this.z=_e(this.z,t,e),this.w=_e(this.w,t,e),this}clampLength(t,e){let n=this.length();return this.divideScalar(n||1).multiplyScalar(_e(n,t,e))}floor(){return this.x=Math.floor(this.x),this.y=Math.floor(this.y),this.z=Math.floor(this.z),this.w=Math.floor(this.w),this}ceil(){return this.x=Math.ceil(this.x),this.y=Math.ceil(this.y),this.z=Math.ceil(this.z),this.w=Math.ceil(this.w),this}round(){return this.x=Math.round(this.x),this.y=Math.round(this.y),this.z=Math.round(this.z),this.w=Math.round(this.w),this}roundToZero(){return this.x=Math.trunc(this.x),this.y=Math.trunc(this.y),this.z=Math.trunc(this.z),this.w=Math.trunc(this.w),this}negate(){return this.x=-this.x,this.y=-this.y,this.z=-this.z,this.w=-this.w,this}dot(t){return this.x*t.x+this.y*t.y+this.z*t.z+this.w*t.w}lengthSq(){return this.x*this.x+this.y*this.y+this.z*this.z+this.w*this.w}length(){return Math.sqrt(this.x*this.x+this.y*this.y+this.z*this.z+this.w*this.w)}manhattanLength(){return Math.abs(this.x)+Math.abs(this.y)+Math.abs(this.z)+Math.abs(this.w)}normalize(){return this.divideScalar(this.length()||1)}setLength(t){return this.normalize().multiplyScalar(t)}lerp(t,e){return this.x+=(t.x-this.x)*e,this.y+=(t.y-this.y)*e,this.z+=(t.z-this.z)*e,this.w+=(t.w-this.w)*e,this}lerpVectors(t,e,n){return this.x=t.x+(e.x-t.x)*n,this.y=t.y+(e.y-t.y)*n,this.z=t.z+(e.z-t.z)*n,this.w=t.w+(e.w-t.w)*n,this}equals(t){return t.x===this.x&&t.y===this.y&&t.z===this.z&&t.w===this.w}fromArray(t,e=0){return this.x=t[e],this.y=t[e+1],this.z=t[e+2],this.w=t[e+3],this}toArray(t=[],e=0){return t[e]=this.x,t[e+1]=this.y,t[e+2]=this.z,t[e+3]=this.w,t}fromBufferAttribute(t,e){return this.x=t.getX(e),this.y=t.getY(e),this.z=t.getZ(e),this.w=t.getW(e),this}random(){return this.x=Math.random(),this.y=Math.random(),this.z=Math.random(),this.w=Math.random(),this}*[Symbol.iterator](){yield this.x,yield this.y,yield this.z,yield this.w}}class uc extends Ci{constructor(t=1,e=1,n={}){super(),n=Object.assign({generateMipmaps:!1,internalFormat:null,minFilter:1006,depthBuffer:!0,stencilBuffer:!1,resolveColorBuffer:!0,resolveDepthBuffer:!0,resolveStencilBuffer:!0,storeMultisampledColorBuffer:!0,storeMultisampledDepthBuffer:!0,storeMultisampledStencilBuffer:!0,depthTexture:null,samples:0,count:1,depth:1,multiview:!1,useArrayDepthTexture:!1},n),this.isRenderTarget=!0,this.width=t,this.height=e,this.depth=n.depth,this.scissor=new Ye(0,0,t,e),this.scissorTest=!1,this.viewport=new Ye(0,0,t,e),this.textures=[];let i=n.count;for(let s=0;s<i;s++)this.textures[s]=new fn({width:t,height:e,depth:n.depth}),this.textures[s].isRenderTargetTexture=!0,this.textures[s].renderTarget=this;this._setTextureOptions(n),this.depthBuffer=n.depthBuffer,this.stencilBuffer=n.stencilBuffer,this.resolveColorBuffer=n.resolveColorBuffer,this.resolveDepthBuffer=n.resolveDepthBuffer,this.resolveStencilBuffer=n.resolveStencilBuffer,this.storeMultisampledColorBuffer=n.storeMultisampledColorBuffer,this.storeMultisampledDepthBuffer=n.storeMultisampledDepthBuffer,this.storeMultisampledStencilBuffer=n.storeMultisampledStencilBuffer,this._depthTexture=null,this.depthTexture=n.depthTexture,this.samples=n.samples,this.multiview=n.multiview,this.useArrayDepthTexture=n.useArrayDepthTexture}_setTextureOptions(t={}){let e={minFilter:1006,generateMipmaps:!1,flipY:!1,internalFormat:null};if(t.mapping!==void 0)e.mapping=t.mapping;if(t.wrapS!==void 0)e.wrapS=t.wrapS;if(t.wrapT!==void 0)e.wrapT=t.wrapT;if(t.wrapR!==void 0)e.wrapR=t.wrapR;if(t.magFilter!==void 0)e.magFilter=t.magFilter;if(t.minFilter!==void 0)e.minFilter=t.minFilter;if(t.format!==void 0)e.format=t.format;if(t.type!==void 0)e.type=t.type;if(t.anisotropy!==void 0)e.anisotropy=t.anisotropy;if(t.colorSpace!==void 0)e.colorSpace=t.colorSpace;if(t.flipY!==void 0)e.flipY=t.flipY;if(t.generateMipmaps!==void 0)e.generateMipmaps=t.generateMipmaps;if(t.mipmapsAutoUpdate!==void 0)e.mipmapsAutoUpdate=t.mipmapsAutoUpdate;if(t.internalFormat!==void 0)e.internalFormat=t.internalFormat;for(let n=0;n<this.textures.length;n++)this.textures[n].setValues(e)}get texture(){return this.textures[0]}set texture(t){this.textures[0]=t}set depthTexture(t){if(this._depthTexture!==null&&this._depthTexture.renderTarget===this)this._depthTexture.renderTarget=null;if(t!==null&&t.renderTarget===null)t.renderTarget=this;this._depthTexture=t}get depthTexture(){return this._depthTexture}setSize(t,e,n=1){if(this.width!==t||this.height!==e||this.depth!==n){this.width=t,this.height=e,this.depth=n;for(let i=0,s=this.textures.length;i<s;i++)if(this.textures[i].image.width=t,this.textures[i].image.height=e,this.textures[i].image.depth=n,this.textures[i].isData3DTexture!==!0)this.textures[i].isArrayTexture=this.textures[i].image.depth>1;this.dispose()}this.viewport.set(0,0,t,e),this.scissor.set(0,0,t,e)}clone(){return new this.constructor().copy(this)}copy(t){this.width=t.width,this.height=t.height,this.depth=t.depth,this.scissor.copy(t.scissor),this.scissorTest=t.scissorTest,this.viewport.copy(t.viewport),this.textures.length=0;for(let e=0,n=t.textures.length;e<n;e++){this.textures[e]=t.textures[e].clone(),this.textures[e].isRenderTargetTexture=!0,this.textures[e].renderTarget=this;let i=Object.assign({},t.textures[e].image);this.textures[e].source=new Tr(i)}if(this.depthBuffer=t.depthBuffer,this.stencilBuffer=t.stencilBuffer,this.resolveColorBuffer=t.resolveColorBuffer,this.resolveDepthBuffer=t.resolveDepthBuffer,this.resolveStencilBuffer=t.resolveStencilBuffer,this.storeMultisampledColorBuffer=t.storeMultisampledColorBuffer,this.storeMultisampledDepthBuffer=t.storeMultisampledDepthBuffer,this.storeMultisampledStencilBuffer=t.storeMultisampledStencilBuffer,t.depthTexture!==null)if(t.depthTexture.renderTarget===t){let e=t.depthTexture.clone();e.renderTarget=null,this.depthTexture=e}else this.depthTexture=t.depthTexture;else this.depthTexture=null;return this.samples=t.samples,this.multiview=t.multiview,this.useArrayDepthTexture=t.useArrayDepthTexture,this}dispose(){this.dispatchEvent({type:"dispose"})}}class Rn extends uc{constructor(t=1,e=1,n={}){super(t,e,n),this.isWebGLRenderTarget=!0}}class Ga extends fn{constructor(t=null,e=1,n=1,i=1){super(null),this.isDataArrayTexture=!0,this.image={data:t,width:e,height:n,depth:i},this.magFilter=1003,this.minFilter=1003,this.wrapR=1001,this.generateMipmaps=!1,this.flipY=!1,this.unpackAlignment=1,this.layerUpdates=new Set}copy(t){return super.copy(t),this.wrapR=t.wrapR,this}addLayerUpdate(t){this.layerUpdates.add(t)}clearLayerUpdates(){this.layerUpdates.clear()}}class dc extends fn{constructor(t=null,e=1,n=1,i=1){super(null),this.isData3DTexture=!0,this.image={data:t,width:e,height:n,depth:i},this.magFilter=1003,this.minFilter=1003,this.wrapR=1001,this.generateMipmaps=!1,this.flipY=!1,this.unpackAlignment=1}copy(t){return super.copy(t),this.wrapR=t.wrapR,this}}class Re{static{this.prototype.isMatrix4=!0}constructor(t,e,n,i,s,r,a,o,l,c,u,d,h,f,g,S){if(this.elements=[1,0,0,0,0,1,0,0,0,0,1,0,0,0,0,1],t!==void 0)this.set(t,e,n,i,s,r,a,o,l,c,u,d,h,f,g,S)}set(t,e,n,i,s,r,a,o,l,c,u,d,h,f,g,S){let p=this.elements;return p[0]=t,p[4]=e,p[8]=n,p[12]=i,p[1]=s,p[5]=r,p[9]=a,p[13]=o,p[2]=l,p[6]=c,p[10]=u,p[14]=d,p[3]=h,p[7]=f,p[11]=g,p[15]=S,this}identity(){return this.set(1,0,0,0,0,1,0,0,0,0,1,0,0,0,0,1),this}clone(){return new Re().fromArray(this.elements)}copy(t){let e=this.elements,n=t.elements;return e[0]=n[0],e[1]=n[1],e[2]=n[2],e[3]=n[3],e[4]=n[4],e[5]=n[5],e[6]=n[6],e[7]=n[7],e[8]=n[8],e[9]=n[9],e[10]=n[10],e[11]=n[11],e[12]=n[12],e[13]=n[13],e[14]=n[14],e[15]=n[15],this}copyPosition(t){let e=this.elements,n=t.elements;return e[12]=n[12],e[13]=n[13],e[14]=n[14],this}setFromMatrix3(t){let e=t.elements;return this.set(e[0],e[3],e[6],0,e[1],e[4],e[7],0,e[2],e[5],e[8],0,0,0,0,1),this}extractBasis(t,e,n){if(this.determinantAffine()===0)return t.set(1,0,0),e.set(0,1,0),n.set(0,0,1),this;return t.setFromMatrixColumn(this,0),e.setFromMatrixColumn(this,1),n.setFromMatrixColumn(this,2),this}makeBasis(t,e,n){return this.set(t.x,e.x,n.x,0,t.y,e.y,n.y,0,t.z,e.z,n.z,0,0,0,0,1),this}extractRotation(t){if(t.determinantAffine()===0)return this.identity();let e=this.elements,n=t.elements,i=1/bs.setFromMatrixColumn(t,0).length(),s=1/bs.setFromMatrixColumn(t,1).length(),r=1/bs.setFromMatrixColumn(t,2).length();return e[0]=n[0]*i,e[1]=n[1]*i,e[2]=n[2]*i,e[3]=0,e[4]=n[4]*s,e[5]=n[5]*s,e[6]=n[6]*s,e[7]=0,e[8]=n[8]*r,e[9]=n[9]*r,e[10]=n[10]*r,e[11]=0,e[12]=0,e[13]=0,e[14]=0,e[15]=1,this}makeRotationFromEuler(t){let e=this.elements,{x:n,y:i,z:s}=t,r=Math.cos(n),a=Math.sin(n),o=Math.cos(i),l=Math.sin(i),c=Math.cos(s),u=Math.sin(s);if(t.order==="XYZ"){let d=r*c,h=r*u,f=a*c,g=a*u;e[0]=o*c,e[4]=-o*u,e[8]=l,e[1]=h+f*l,e[5]=d-g*l,e[9]=-a*o,e[2]=g-d*l,e[6]=f+h*l,e[10]=r*o}else if(t.order==="YXZ"){let d=o*c,h=o*u,f=l*c,g=l*u;e[0]=d+g*a,e[4]=f*a-h,e[8]=r*l,e[1]=r*u,e[5]=r*c,e[9]=-a,e[2]=h*a-f,e[6]=g+d*a,e[10]=r*o}else if(t.order==="ZXY"){let d=o*c,h=o*u,f=l*c,g=l*u;e[0]=d-g*a,e[4]=-r*u,e[8]=f+h*a,e[1]=h+f*a,e[5]=r*c,e[9]=g-d*a,e[2]=-r*l,e[6]=a,e[10]=r*o}else if(t.order==="ZYX"){let d=r*c,h=r*u,f=a*c,g=a*u;e[0]=o*c,e[4]=f*l-h,e[8]=d*l+g,e[1]=o*u,e[5]=g*l+d,e[9]=h*l-f,e[2]=-l,e[6]=a*o,e[10]=r*o}else if(t.order==="YZX"){let d=r*o,h=r*l,f=a*o,g=a*l;e[0]=o*c,e[4]=g-d*u,e[8]=f*u+h,e[1]=u,e[5]=r*c,e[9]=-a*c,e[2]=-l*c,e[6]=h*u+f,e[10]=d-g*u}else if(t.order==="XZY"){let d=r*o,h=r*l,f=a*o,g=a*l;e[0]=o*c,e[4]=-u,e[8]=l*c,e[1]=d*u+g,e[5]=r*c,e[9]=h*u-f,e[2]=f*u-h,e[6]=a*c,e[10]=g*u+d}return e[3]=0,e[7]=0,e[11]=0,e[12]=0,e[13]=0,e[14]=0,e[15]=1,this}makeRotationFromQuaternion(t){return this.compose(ep,t,np)}lookAt(t,e,n){let i=this.elements;if(Nn.subVectors(t,e),Nn.lengthSq()===0)Nn.z=1;if(Nn.normalize(),Ui.crossVectors(n,Nn),Ui.lengthSq()===0){if(Math.abs(n.z)===1)Nn.x+=1e-4;else Nn.z+=1e-4;Nn.normalize(),Ui.crossVectors(n,Nn)}return Ui.normalize(),ta.crossVectors(Nn,Ui),i[0]=Ui.x,i[4]=ta.x,i[8]=Nn.x,i[1]=Ui.y,i[5]=ta.y,i[9]=Nn.y,i[2]=Ui.z,i[6]=ta.z,i[10]=Nn.z,this}multiply(t){return this.multiplyMatrices(this,t)}premultiply(t){return this.multiplyMatrices(t,this)}multiplyMatrices(t,e){let n=t.elements,i=e.elements,s=this.elements,r=n[0],a=n[4],o=n[8],l=n[12],c=n[1],u=n[5],d=n[9],h=n[13],f=n[2],g=n[6],S=n[10],p=n[14],m=n[3],T=n[7],w=n[11],b=n[15],C=i[0],D=i[4],_=i[8],M=i[12],P=i[1],V=i[5],N=i[9],W=i[13],rt=i[2],I=i[6],Y=i[10],j=i[14],k=i[3],J=i[7],nt=i[11],ot=i[15];return s[0]=r*C+a*P+o*rt+l*k,s[4]=r*D+a*V+o*I+l*J,s[8]=r*_+a*N+o*Y+l*nt,s[12]=r*M+a*W+o*j+l*ot,s[1]=c*C+u*P+d*rt+h*k,s[5]=c*D+u*V+d*I+h*J,s[9]=c*_+u*N+d*Y+h*nt,s[13]=c*M+u*W+d*j+h*ot,s[2]=f*C+g*P+S*rt+p*k,s[6]=f*D+g*V+S*I+p*J,s[10]=f*_+g*N+S*Y+p*nt,s[14]=f*M+g*W+S*j+p*ot,s[3]=m*C+T*P+w*rt+b*k,s[7]=m*D+T*V+w*I+b*J,s[11]=m*_+T*N+w*Y+b*nt,s[15]=m*M+T*W+w*j+b*ot,this}multiplyScalar(t){let e=this.elements;return e[0]*=t,e[4]*=t,e[8]*=t,e[12]*=t,e[1]*=t,e[5]*=t,e[9]*=t,e[13]*=t,e[2]*=t,e[6]*=t,e[10]*=t,e[14]*=t,e[3]*=t,e[7]*=t,e[11]*=t,e[15]*=t,this}determinant(){let t=this.elements,e=t[0],n=t[4],i=t[8],s=t[12],r=t[1],a=t[5],o=t[9],l=t[13],c=t[2],u=t[6],d=t[10],h=t[14],f=t[3],g=t[7],S=t[11],p=t[15],m=o*h-l*d,T=a*h-l*u,w=a*d-o*u,b=r*h-l*c,C=r*d-o*c,D=r*u-a*c;return e*(g*m-S*T+p*w)-n*(f*m-S*b+p*C)+i*(f*T-g*b+p*D)-s*(f*w-g*C+S*D)}determinantAffine(){let t=this.elements,e=t[0],n=t[4],i=t[8],s=t[1],r=t[5],a=t[9],o=t[2],l=t[6],c=t[10];return e*(r*c-a*l)-n*(s*c-a*o)+i*(s*l-r*o)}transpose(){let t=this.elements,e;return e=t[1],t[1]=t[4],t[4]=e,e=t[2],t[2]=t[8],t[8]=e,e=t[6],t[6]=t[9],t[9]=e,e=t[3],t[3]=t[12],t[12]=e,e=t[7],t[7]=t[13],t[13]=e,e=t[11],t[11]=t[14],t[14]=e,this}setPosition(t,e,n){let i=this.elements;if(t.isVector3)i[12]=t.x,i[13]=t.y,i[14]=t.z;else i[12]=t,i[13]=e,i[14]=n;return this}invert(){let t=this.elements,e=t[0],n=t[1],i=t[2],s=t[3],r=t[4],a=t[5],o=t[6],l=t[7],c=t[8],u=t[9],d=t[10],h=t[11],f=t[12],g=t[13],S=t[14],p=t[15],m=e*a-n*r,T=e*o-i*r,w=e*l-s*r,b=n*o-i*a,C=n*l-s*a,D=i*l-s*o,_=c*g-u*f,M=c*S-d*f,P=c*p-h*f,V=u*S-d*g,N=u*p-h*g,W=d*p-h*S,rt=m*W-T*N+w*V+b*P-C*M+D*_;if(rt===0)return this.set(0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,0);let I=1/rt;return t[0]=(a*W-o*N+l*V)*I,t[1]=(i*N-n*W-s*V)*I,t[2]=(g*D-S*C+p*b)*I,t[3]=(d*C-u*D-h*b)*I,t[4]=(o*P-r*W-l*M)*I,t[5]=(e*W-i*P+s*M)*I,t[6]=(S*w-f*D-p*T)*I,t[7]=(c*D-d*w+h*T)*I,t[8]=(r*N-a*P+l*_)*I,t[9]=(n*P-e*N-s*_)*I,t[10]=(f*C-g*w+p*m)*I,t[11]=(u*w-c*C-h*m)*I,t[12]=(a*M-r*V-o*_)*I,t[13]=(e*V-n*M+i*_)*I,t[14]=(g*T-f*b-S*m)*I,t[15]=(c*b-u*T+d*m)*I,this}scale(t){let e=this.elements,{x:n,y:i,z:s}=t;return e[0]*=n,e[4]*=i,e[8]*=s,e[1]*=n,e[5]*=i,e[9]*=s,e[2]*=n,e[6]*=i,e[10]*=s,e[3]*=n,e[7]*=i,e[11]*=s,this}getMaxScaleOnAxis(){let t=this.elements,e=t[0]*t[0]+t[1]*t[1]+t[2]*t[2],n=t[4]*t[4]+t[5]*t[5]+t[6]*t[6],i=t[8]*t[8]+t[9]*t[9]+t[10]*t[10];return Math.sqrt(Math.max(e,n,i))}makeTranslation(t,e,n){if(t.isVector3)this.set(1,0,0,t.x,0,1,0,t.y,0,0,1,t.z,0,0,0,1);else this.set(1,0,0,t,0,1,0,e,0,0,1,n,0,0,0,1);return this}makeRotationX(t){let e=Math.cos(t),n=Math.sin(t);return this.set(1,0,0,0,0,e,-n,0,0,n,e,0,0,0,0,1),this}makeRotationY(t){let e=Math.cos(t),n=Math.sin(t);return this.set(e,0,n,0,0,1,0,0,-n,0,e,0,0,0,0,1),this}makeRotationZ(t){let e=Math.cos(t),n=Math.sin(t);return this.set(e,-n,0,0,n,e,0,0,0,0,1,0,0,0,0,1),this}makeRotationAxis(t,e){let n=Math.cos(e),i=Math.sin(e),s=1-n,{x:r,y:a,z:o}=t,l=s*r,c=s*a;return this.set(l*r+n,l*a-i*o,l*o+i*a,0,l*a+i*o,c*a+n,c*o-i*r,0,l*o-i*a,c*o+i*r,s*o*o+n,0,0,0,0,1),this}makeScale(t,e,n){return this.set(t,0,0,0,0,e,0,0,0,0,n,0,0,0,0,1),this}makeShear(t,e,n,i,s,r){return this.set(1,n,s,0,t,1,r,0,e,i,1,0,0,0,0,1),this}compose(t,e,n){let i=this.elements,{_x:s,_y:r,_z:a,_w:o}=e,l=s+s,c=r+r,u=a+a,d=s*l,h=s*c,f=s*u,g=r*c,S=r*u,p=a*u,m=o*l,T=o*c,w=o*u,{x:b,y:C,z:D}=n;return i[0]=(1-(g+p))*b,i[1]=(h+w)*b,i[2]=(f-T)*b,i[3]=0,i[4]=(h-w)*C,i[5]=(1-(d+p))*C,i[6]=(S+m)*C,i[7]=0,i[8]=(f+T)*D,i[9]=(S-m)*D,i[10]=(1-(d+g))*D,i[11]=0,i[12]=t.x,i[13]=t.y,i[14]=t.z,i[15]=1,this}decompose(t,e,n){let i=this.elements;t.x=i[12],t.y=i[13],t.z=i[14];let s=this.determinantAffine();if(s===0)return n.set(1,1,1),e.identity(),this;let r=bs.set(i[0],i[1],i[2]).length(),a=bs.set(i[4],i[5],i[6]).length(),o=bs.set(i[8],i[9],i[10]).length();if(s<0)r=-r;ti.copy(this);let l=1/r,c=1/a,u=1/o;return ti.elements[0]*=l,ti.elements[1]*=l,ti.elements[2]*=l,ti.elements[4]*=c,ti.elements[5]*=c,ti.elements[6]*=c,ti.elements[8]*=u,ti.elements[9]*=u,ti.elements[10]*=u,e.setFromRotationMatrix(ti),n.x=r,n.y=a,n.z=o,this}makePerspective(t,e,n,i,s,r,a=2e3,o=!1){let l=this.elements,c=2*s/(e-t),u=2*s/(n-i),d=(e+t)/(e-t),h=(n+i)/(n-i),f,g;if(o)f=s/(r-s),g=r*s/(r-s);else if(a===2e3)f=-(r+s)/(r-s),g=-2*r*s/(r-s);else if(a===2001)f=-r/(r-s),g=-r*s/(r-s);else throw Error("THREE.Matrix4.makePerspective(): Invalid coordinate system: "+a);return l[0]=c,l[4]=0,l[8]=d,l[12]=0,l[1]=0,l[5]=u,l[9]=h,l[13]=0,l[2]=0,l[6]=0,l[10]=f,l[14]=g,l[3]=0,l[7]=0,l[11]=-1,l[15]=0,this}makeOrthographic(t,e,n,i,s,r,a=2e3,o=!1){let l=this.elements,c=2/(e-t),u=2/(n-i),d=-(e+t)/(e-t),h=-(n+i)/(n-i),f,g;if(o)f=1/(r-s),g=r/(r-s);else if(a===2e3)f=-2/(r-s),g=-(r+s)/(r-s);else if(a===2001)f=-1/(r-s),g=-s/(r-s);else throw Error("THREE.Matrix4.makeOrthographic(): Invalid coordinate system: "+a);return l[0]=c,l[4]=0,l[8]=0,l[12]=d,l[1]=0,l[5]=u,l[9]=0,l[13]=h,l[2]=0,l[6]=0,l[10]=f,l[14]=g,l[3]=0,l[7]=0,l[11]=0,l[15]=1,this}equals(t){let e=this.elements,n=t.elements;for(let i=0;i<16;i++)if(e[i]!==n[i])return!1;return!0}fromArray(t,e=0){for(let n=0;n<16;n++)this.elements[n]=t[n+e];return this}toArray(t=[],e=0){let n=this.elements;return t[e]=n[0],t[e+1]=n[1],t[e+2]=n[2],t[e+3]=n[3],t[e+4]=n[4],t[e+5]=n[5],t[e+6]=n[6],t[e+7]=n[7],t[e+8]=n[8],t[e+9]=n[9],t[e+10]=n[10],t[e+11]=n[11],t[e+12]=n[12],t[e+13]=n[13],t[e+14]=n[14],t[e+15]=n[15],t}}var bs=new B,ti=new Re,ep=new B(0,0,0),np=new B(1,1,1),Ui=new B,ta=new B,Nn=new B,Th=new Re,wh=new Ke;class Un{constructor(t=0,e=0,n=0,i=Un.DEFAULT_ORDER){this.isEuler=!0,this._x=t,this._y=e,this._z=n,this._order=i}get x(){return this._x}set x(t){this._x=t,this._onChangeCallback()}get y(){return this._y}set y(t){this._y=t,this._onChangeCallback()}get z(){return this._z}set z(t){this._z=t,this._onChangeCallback()}get order(){return this._order}set order(t){this._order=t,this._onChangeCallback()}set(t,e,n,i=this._order){return this._x=t,this._y=e,this._z=n,this._order=i,this._onChangeCallback(),this}clone(){return new this.constructor(this._x,this._y,this._z,this._order)}copy(t){return this._x=t._x,this._y=t._y,this._z=t._z,this._order=t._order,this._onChangeCallback(),this}setFromRotationMatrix(t,e=this._order,n=!0){let i=t.elements,s=i[0],r=i[4],a=i[8],o=i[1],l=i[5],c=i[9],u=i[2],d=i[6],h=i[10];switch(e){case"XYZ":if(this._y=Math.asin(_e(a,-1,1)),Math.abs(a)<.9999999)this._x=Math.atan2(-c,h),this._z=Math.atan2(-r,s);else this._x=Math.atan2(d,l),this._z=0;break;case"YXZ":if(this._x=Math.asin(-_e(c,-1,1)),Math.abs(c)<.9999999)this._y=Math.atan2(a,h),this._z=Math.atan2(o,l);else this._y=Math.atan2(-u,s),this._z=0;break;case"ZXY":if(this._x=Math.asin(_e(d,-1,1)),Math.abs(d)<.9999999)this._y=Math.atan2(-u,h),this._z=Math.atan2(-r,l);else this._y=0,this._z=Math.atan2(o,s);break;case"ZYX":if(this._y=Math.asin(-_e(u,-1,1)),Math.abs(u)<.9999999)this._x=Math.atan2(d,h),this._z=Math.atan2(o,s);else this._x=0,this._z=Math.atan2(-r,l);break;case"YZX":if(this._z=Math.asin(_e(o,-1,1)),Math.abs(o)<.9999999)this._x=Math.atan2(-c,l),this._y=Math.atan2(-u,s);else this._x=0,this._y=Math.atan2(a,h);break;case"XZY":if(this._z=Math.asin(-_e(r,-1,1)),Math.abs(r)<.9999999)this._x=Math.atan2(d,l),this._y=Math.atan2(a,s);else this._x=Math.atan2(-c,h),this._y=0;break;default:te("Euler: .setFromRotationMatrix() encountered an unknown order: "+e)}if(this._order=e,n===!0)this._onChangeCallback();return this}setFromQuaternion(t,e,n){return Th.makeRotationFromQuaternion(t),this.setFromRotationMatrix(Th,e,n)}setFromVector3(t,e=this._order){return this.set(t.x,t.y,t.z,e)}reorder(t){return wh.setFromEuler(this),this.setFromQuaternion(wh,t)}equals(t){return t._x===this._x&&t._y===this._y&&t._z===this._z&&t._order===this._order}fromArray(t){if(this._x=t[0],this._y=t[1],this._z=t[2],t[3]!==void 0)this._order=t[3];return this._onChangeCallback(),this}toArray(t=[],e=0){return t[e]=this._x,t[e+1]=this._y,t[e+2]=this._z,t[e+3]=this._order,t}_onChange(t){return this._onChangeCallback=t,this}_onChangeCallback(){}*[Symbol.iterator](){yield this._x,yield this._y,yield this._z,yield this._order}}Un.DEFAULT_ORDER="XYZ";class wr{constructor(){this.mask=1}set(t){this.mask=(1<<t|0)>>>0}enable(t){this.mask|=1<<t|0}enableAll(){this.mask=-1}toggle(t){this.mask^=1<<t|0}disable(t){this.mask&=~(1<<t|0)}disableAll(){this.mask=0}test(t){return(this.mask&t.mask)!==0}isEnabled(t){return(this.mask&(1<<t|0))!==0}}var ip=0,Ah=new B,Es=new Ke,Mi=new Re,ea=new B,ar=new B,sp=new B,rp=new Ke,Rh=new B(1,0,0),Ch=new B(0,1,0),Ih=new B(0,0,1),Ph={type:"added"},ap={type:"removed"},Ts={type:"childadded",child:null},Bo={type:"childremoved",child:null};class cn extends Ci{constructor(){super(),this.isObject3D=!0,Object.defineProperty(this,"id",{value:ip++}),this.uuid=Ys(),this.name="",this.type="Object3D",this.parent=null,this.children=[],this.up=cn.DEFAULT_UP.clone();let t=new B,e=new Un,n=new Ke,i=new B(1,1,1);function s(){n.setFromEuler(e,!1)}function r(){e.setFromQuaternion(n,void 0,!1)}e._onChange(s),n._onChange(r),Object.defineProperties(this,{position:{configurable:!0,enumerable:!0,value:t},rotation:{configurable:!0,enumerable:!0,value:e},quaternion:{configurable:!0,enumerable:!0,value:n},scale:{configurable:!0,enumerable:!0,value:i},modelViewMatrix:{value:new Re},normalMatrix:{value:new oe}}),this.matrix=new Re,this.matrixWorld=new Re,this.matrixAutoUpdate=cn.DEFAULT_MATRIX_AUTO_UPDATE,this.matrixWorldAutoUpdate=cn.DEFAULT_MATRIX_WORLD_AUTO_UPDATE,this.matrixWorldNeedsUpdate=!1,this.layers=new wr,this.visible=!0,this.castShadow=!1,this.receiveShadow=!1,this.frustumCulled=!0,this.renderOrder=0,this.animations=[],this.customDepthMaterial=void 0,this.customDistanceMaterial=void 0,this.static=!1,this.userData={},this.pivot=null}onBeforeShadow(){}onAfterShadow(){}onBeforeRender(){}onAfterRender(){}applyMatrix4(t){if(this.matrixAutoUpdate)this.updateMatrix();if(this.matrix.premultiply(t),this.matrix.decompose(this.position,this.quaternion,this.scale),this.pivot!==null)this.position.copy(this.pivot).applyMatrix4(this.matrix).sub(this.pivot)}applyQuaternion(t){return this.quaternion.premultiply(t),this}setRotationFromAxisAngle(t,e){this.quaternion.setFromAxisAngle(t,e)}setRotationFromEuler(t){this.quaternion.setFromEuler(t,!0)}setRotationFromMatrix(t){this.quaternion.setFromRotationMatrix(t)}setRotationFromQuaternion(t){this.quaternion.copy(t)}rotateOnAxis(t,e){return Es.setFromAxisAngle(t,e),this.quaternion.multiply(Es),this}rotateOnWorldAxis(t,e){return Es.setFromAxisAngle(t,e),this.quaternion.premultiply(Es),this}rotateX(t){return this.rotateOnAxis(Rh,t)}rotateY(t){return this.rotateOnAxis(Ch,t)}rotateZ(t){return this.rotateOnAxis(Ih,t)}translateOnAxis(t,e){return Ah.copy(t).applyQuaternion(this.quaternion),this.position.add(Ah.multiplyScalar(e)),this}translateX(t){return this.translateOnAxis(Rh,t)}translateY(t){return this.translateOnAxis(Ch,t)}translateZ(t){return this.translateOnAxis(Ih,t)}localToWorld(t){return this.updateWorldMatrix(!0,!1),t.applyMatrix4(this.matrixWorld)}worldToLocal(t){return this.updateWorldMatrix(!0,!1),t.applyMatrix4(Mi.copy(this.matrixWorld).invert())}lookAt(t,e,n){if(t.isVector3)ea.copy(t);else ea.set(t,e,n);let i=this.parent;if(this.updateWorldMatrix(!0,!1),ar.setFromMatrixPosition(this.matrixWorld),this.isCamera||this.isLight)Mi.lookAt(ar,ea,this.up);else Mi.lookAt(ea,ar,this.up);if(this.quaternion.setFromRotationMatrix(Mi),i)Mi.extractRotation(i.matrixWorld),Es.setFromRotationMatrix(Mi),this.quaternion.premultiply(Es.invert())}add(t){if(arguments.length>1){for(let e=0;e<arguments.length;e++)this.add(arguments[e]);return this}if(t===this)return ee("Object3D.add: object can't be added as a child of itself.",t),this;if(t&&t.isObject3D)t.removeFromParent(),t.parent=this,this.children.push(t),t.dispatchEvent(Ph),Ts.child=t,this.dispatchEvent(Ts),Ts.child=null;else ee("Object3D.add: object not an instance of THREE.Object3D.",t);return this}remove(t){if(arguments.length>1){for(let n=0;n<arguments.length;n++)this.remove(arguments[n]);return this}let e=this.children.indexOf(t);if(e!==-1)t.parent=null,this.children.splice(e,1),t.dispatchEvent(ap),Bo.child=t,this.dispatchEvent(Bo),Bo.child=null;return this}removeFromParent(){let t=this.parent;if(t!==null)t.remove(this);return this}clear(){return this.remove(...this.children)}attach(t){if(this.updateWorldMatrix(!0,!1),Mi.copy(this.matrixWorld).invert(),t.parent!==null)t.parent.updateWorldMatrix(!0,!1),Mi.multiply(t.parent.matrixWorld);return t.applyMatrix4(Mi),t.removeFromParent(),t.parent=this,this.children.push(t),t.updateWorldMatrix(!1,!0),t.dispatchEvent(Ph),Ts.child=t,this.dispatchEvent(Ts),Ts.child=null,this}getObjectById(t){return this.getObjectByProperty("id",t)}getObjectByName(t){return this.getObjectByProperty("name",t)}getObjectByProperty(t,e){if(this[t]===e)return this;for(let n=0,i=this.children.length;n<i;n++){let r=this.children[n].getObjectByProperty(t,e);if(r!==void 0)return r}return}getObjectsByProperty(t,e,n=[]){if(this[t]===e)n.push(this);let i=this.children;for(let s=0,r=i.length;s<r;s++)i[s].getObjectsByProperty(t,e,n);return n}getWorldPosition(t){return this.updateWorldMatrix(!0,!1),t.setFromMatrixPosition(this.matrixWorld)}getWorldQuaternion(t){return this.updateWorldMatrix(!0,!1),this.matrixWorld.decompose(ar,t,sp),t}getWorldScale(t){return this.updateWorldMatrix(!0,!1),this.matrixWorld.decompose(ar,rp,t),t}getWorldDirection(t){this.updateWorldMatrix(!0,!1);let e=this.matrixWorld.elements;return t.set(e[8],e[9],e[10]).normalize()}raycast(){}intersectsFrustum(){return!0}traverse(t){t(this);let e=this.children;for(let n=0,i=e.length;n<i;n++)e[n].traverse(t)}traverseVisible(t){if(this.visible===!1)return;t(this);let e=this.children;for(let n=0,i=e.length;n<i;n++)e[n].traverseVisible(t)}traverseAncestors(t){let e=this.parent;if(e!==null)t(e),e.traverseAncestors(t)}updateMatrix(){this.matrix.compose(this.position,this.quaternion,this.scale);let t=this.pivot;if(t!==null){let{x:e,y:n,z:i}=t,s=this.matrix.elements;s[12]+=e-s[0]*e-s[4]*n-s[8]*i,s[13]+=n-s[1]*e-s[5]*n-s[9]*i,s[14]+=i-s[2]*e-s[6]*n-s[10]*i}this.matrixWorldNeedsUpdate=!0}updateMatrixWorld(t){if(this.matrixAutoUpdate)this.updateMatrix();if(this.matrixWorldNeedsUpdate||t){if(this.matrixWorldAutoUpdate===!0)if(this.parent===null)this.matrixWorld.copy(this.matrix);else this.matrixWorld.multiplyMatrices(this.parent.matrixWorld,this.matrix);this.matrixWorldNeedsUpdate=!1,t=!0}let e=this.children;for(let n=0,i=e.length;n<i;n++)e[n].updateMatrixWorld(t)}updateWorldMatrix(t,e,n=!1){let i=this.parent;if(t===!0&&i!==null)i.updateWorldMatrix(!0,!1);if(this.matrixAutoUpdate)this.updateMatrix();if(this.matrixWorldNeedsUpdate||n){if(this.matrixWorldAutoUpdate===!0)if(this.parent===null)this.matrixWorld.copy(this.matrix);else this.matrixWorld.multiplyMatrices(this.parent.matrixWorld,this.matrix);this.matrixWorldNeedsUpdate=!1,n=!0}if(e===!0){let s=this.children;for(let r=0,a=s.length;r<a;r++)s[r].updateWorldMatrix(!1,!0,n)}}toJSON(t){let e=t===void 0||typeof t==="string",n={};if(e)t={geometries:{},materials:{},textures:{},images:{},shapes:{},skeletons:{},animations:{},nodes:{}},n.metadata={version:4.7,type:"Object",generator:"Object3D.toJSON"};let i={};if(i.uuid=this.uuid,i.type=this.type,i.name=this.name,i.castShadow=this.castShadow,i.receiveShadow=this.receiveShadow,i.visible=this.visible,i.frustumCulled=this.frustumCulled,i.renderOrder=this.renderOrder,i.static=this.static,i.matrixAutoUpdate=this.matrixAutoUpdate,Object.keys(this.userData).length>0)i.userData=this.userData;if(i.layers=this.layers.mask,i.matrix=this.matrix.toArray(),i.up=this.up.toArray(),this.pivot!==null)i.pivot=this.pivot.toArray();if(this.morphTargetDictionary!==void 0)i.morphTargetDictionary=Object.assign({},this.morphTargetDictionary);if(this.morphTargetInfluences!==void 0)i.morphTargetInfluences=this.morphTargetInfluences.slice();if(this.isInstancedMesh){if(i.type="InstancedMesh",i.count=this.count,i.instanceMatrix=this.instanceMatrix.toJSON(),this.instanceColor!==null)i.instanceColor=this.instanceColor.toJSON()}if(this.isBatchedMesh){if(i.type="BatchedMesh",i.perObjectFrustumCulled=this.perObjectFrustumCulled,i.sortObjects=this.sortObjects,i.drawRanges=this._drawRanges,i.reservedRanges=this._reservedRanges,i.geometryInfo=this._geometryInfo.map((a)=>({...a,boundingBox:a.boundingBox?a.boundingBox.toJSON():void 0,boundingSphere:a.boundingSphere?a.boundingSphere.toJSON():void 0})),i.instanceInfo=this._instanceInfo.map((a)=>({...a})),i.availableInstanceIds=this._availableInstanceIds.slice(),i.availableGeometryIds=this._availableGeometryIds.slice(),i.nextIndexStart=this._nextIndexStart,i.nextVertexStart=this._nextVertexStart,i.geometryCount=this._geometryCount,i.maxInstanceCount=this._maxInstanceCount,i.maxVertexCount=this._maxVertexCount,i.maxIndexCount=this._maxIndexCount,i.geometryInitialized=this._geometryInitialized,i.matricesTexture=this._matricesTexture.toJSON(t),i.indirectTexture=this._indirectTexture.toJSON(t),this._colorsTexture!==null)i.colorsTexture=this._colorsTexture.toJSON(t);if(this.boundingSphere!==null)i.boundingSphere=this.boundingSphere.toJSON();if(this.boundingBox!==null)i.boundingBox=this.boundingBox.toJSON()}function s(a,o){if(a[o.uuid]===void 0)a[o.uuid]=o.toJSON(t);return o.uuid}if(this.isScene){if(this.background){if(this.background.isColor)i.background=this.background.toJSON();else if(this.background.isTexture)i.background=this.background.toJSON(t).uuid}if(this.environment&&this.environment.isTexture&&this.environment.isRenderTargetTexture!==!0)i.environment=this.environment.toJSON(t).uuid}else if(this.isMesh||this.isLine||this.isPoints){i.geometry=s(t.geometries,this.geometry);let a=this.geometry.parameters;if(a!==void 0&&a.shapes!==void 0){let o=a.shapes;if(Array.isArray(o))for(let l=0,c=o.length;l<c;l++){let u=o[l];s(t.shapes,u)}else s(t.shapes,o)}}if(this.isSkinnedMesh){if(i.bindMode=this.bindMode,i.bindMatrix=this.bindMatrix.toArray(),this.skeleton!==void 0)s(t.skeletons,this.skeleton),i.skeleton=this.skeleton.uuid}if(this.material!==void 0)if(Array.isArray(this.material)){let a=[];for(let o=0,l=this.material.length;o<l;o++)a.push(s(t.materials,this.material[o]));i.material=a}else i.material=s(t.materials,this.material);if(this.children.length>0){i.children=[];for(let a=0;a<this.children.length;a++)i.children.push(this.children[a].toJSON(t).object)}if(this.animations.length>0){i.animations=[];for(let a=0;a<this.animations.length;a++){let o=this.animations[a];i.animations.push(s(t.animations,o))}}if(e){let a=r(t.geometries),o=r(t.materials),l=r(t.textures),c=r(t.images),u=r(t.shapes),d=r(t.skeletons),h=r(t.animations),f=r(t.nodes);if(a.length>0)n.geometries=a;if(o.length>0)n.materials=o;if(l.length>0)n.textures=l;if(c.length>0)n.images=c;if(u.length>0)n.shapes=u;if(d.length>0)n.skeletons=d;if(h.length>0)n.animations=h;if(f.length>0)n.nodes=f}return n.object=i,n;function r(a){let o=[];for(let l in a){let c=a[l];delete c.metadata,o.push(c)}return o}}clone(t){return new this.constructor().copy(this,t)}copy(t,e=!0){if(this.name=t.name,this.up.copy(t.up),this.position.copy(t.position),this.rotation.order=t.rotation.order,this.quaternion.copy(t.quaternion),this.scale.copy(t.scale),this.pivot=t.pivot!==null?t.pivot.clone():null,this.matrix.copy(t.matrix),this.matrixWorld.copy(t.matrixWorld),this.matrixAutoUpdate=t.matrixAutoUpdate,this.matrixWorldAutoUpdate=t.matrixWorldAutoUpdate,this.matrixWorldNeedsUpdate=t.matrixWorldNeedsUpdate,this.layers.mask=t.layers.mask,this.visible=t.visible,this.castShadow=t.castShadow,this.receiveShadow=t.receiveShadow,this.frustumCulled=t.frustumCulled,this.renderOrder=t.renderOrder,this.static=t.static,this.animations=t.animations.slice(),this.userData=JSON.parse(JSON.stringify(t.userData)),e===!0)for(let n=0;n<t.children.length;n++){let i=t.children[n];this.add(i.clone())}return this}dispose(){this.dispatchEvent({type:"dispose"})}}cn.DEFAULT_UP=new B(0,1,0);cn.DEFAULT_MATRIX_AUTO_UPDATE=!0;cn.DEFAULT_MATRIX_WORLD_AUTO_UPDATE=!0;class Fs extends cn{constructor(){super(),this.isGroup=!0,this.type="Group"}}var op={type:"move"};class Ar{constructor(){this._targetRay=null,this._grip=null,this._hand=null}getHandSpace(){if(this._hand===null)this._hand=new Fs,this._hand.matrixAutoUpdate=!1,this._hand.visible=!1,this._hand.joints={},this._hand.inputState={pinching:!1};return this._hand}getTargetRaySpace(){if(this._targetRay===null)this._targetRay=new Fs,this._targetRay.matrixAutoUpdate=!1,this._targetRay.visible=!1,this._targetRay.hasLinearVelocity=!1,this._targetRay.linearVelocity=new B,this._targetRay.hasAngularVelocity=!1,this._targetRay.angularVelocity=new B;return this._targetRay}getGripSpace(){if(this._grip===null)this._grip=new Fs,this._grip.matrixAutoUpdate=!1,this._grip.visible=!1,this._grip.hasLinearVelocity=!1,this._grip.linearVelocity=new B,this._grip.hasAngularVelocity=!1,this._grip.angularVelocity=new B,this._grip.eventsEnabled=!1;return this._grip}dispatchEvent(t){if(this._targetRay!==null)this._targetRay.dispatchEvent(t);if(this._grip!==null)this._grip.dispatchEvent(t);if(this._hand!==null)this._hand.dispatchEvent(t);return this}connect(t){if(t&&t.hand){let e=this._hand;if(e)for(let n of t.hand.values())this._getHandJoint(e,n)}return this.dispatchEvent({type:"connected",data:t}),this}disconnect(t){if(this.dispatchEvent({type:"disconnected",data:t}),this._targetRay!==null)this._targetRay.visible=!1;if(this._grip!==null)this._grip.visible=!1;if(this._hand!==null)this._hand.visible=!1;return this}update(t,e,n){let i=null,s=null,r=null,a=this._targetRay,o=this._grip,l=this._hand;if(t&&e.session.visibilityState!=="visible-blurred"){if(l&&t.hand){r=!0;for(let g of t.hand.values()){let S=e.getJointPose(g,n),p=this._getHandJoint(l,g);if(S!==null)p.matrix.fromArray(S.transform.matrix),p.matrix.decompose(p.position,p.quaternion,p.scale),p.matrixWorldNeedsUpdate=!0,p.jointRadius=S.radius;p.visible=S!==null}let c=l.joints["index-finger-tip"],u=l.joints["thumb-tip"],d=c.position.distanceTo(u.position),h=.02,f=.005;if(l.inputState.pinching&&d>h+f)l.inputState.pinching=!1,this.dispatchEvent({type:"pinchend",handedness:t.handedness,target:this});else if(!l.inputState.pinching&&d<=h-f)l.inputState.pinching=!0,this.dispatchEvent({type:"pinchstart",handedness:t.handedness,target:this})}else if(o!==null&&t.gripSpace){if(s=e.getPose(t.gripSpace,n),s!==null){if(o.matrix.fromArray(s.transform.matrix),o.matrix.decompose(o.position,o.quaternion,o.scale),o.matrixWorldNeedsUpdate=!0,s.linearVelocity)o.hasLinearVelocity=!0,o.linearVelocity.copy(s.linearVelocity);else o.hasLinearVelocity=!1;if(s.angularVelocity)o.hasAngularVelocity=!0,o.angularVelocity.copy(s.angularVelocity);else o.hasAngularVelocity=!1;if(o.eventsEnabled)o.dispatchEvent({type:"gripUpdated",data:t,target:this})}}if(a!==null){if(i=e.getPose(t.targetRaySpace,n),i===null&&s!==null)i=s;if(i!==null){if(a.matrix.fromArray(i.transform.matrix),a.matrix.decompose(a.position,a.quaternion,a.scale),a.matrixWorldNeedsUpdate=!0,i.linearVelocity)a.hasLinearVelocity=!0,a.linearVelocity.copy(i.linearVelocity);else a.hasLinearVelocity=!1;if(i.angularVelocity)a.hasAngularVelocity=!0,a.angularVelocity.copy(i.angularVelocity);else a.hasAngularVelocity=!1;this.dispatchEvent(op)}}}if(a!==null)a.visible=i!==null;if(o!==null)o.visible=s!==null;if(l!==null)l.visible=r!==null;return this}_getHandJoint(t,e){if(t.joints[e.jointName]===void 0){let n=new Fs;n.matrixAutoUpdate=!1,n.visible=!1,t.joints[e.jointName]=n,t.add(n)}return t.joints[e.jointName]}}var td={aliceblue:15792383,antiquewhite:16444375,aqua:65535,aquamarine:8388564,azure:15794175,beige:16119260,bisque:16770244,black:0,blanchedalmond:16772045,blue:255,blueviolet:9055202,brown:10824234,burlywood:14596231,cadetblue:6266528,chartreuse:8388352,chocolate:13789470,coral:16744272,cornflowerblue:6591981,cornsilk:16775388,crimson:14423100,cyan:65535,darkblue:139,darkcyan:35723,darkgoldenrod:12092939,darkgray:11119017,darkgreen:25600,darkgrey:11119017,darkkhaki:12433259,darkmagenta:9109643,darkolivegreen:5597999,darkorange:16747520,darkorchid:10040012,darkred:9109504,darksalmon:15308410,darkseagreen:9419919,darkslateblue:4734347,darkslategray:3100495,darkslategrey:3100495,darkturquoise:52945,darkviolet:9699539,deeppink:16716947,deepskyblue:49151,dimgray:6908265,dimgrey:6908265,dodgerblue:2003199,firebrick:11674146,floralwhite:16775920,forestgreen:2263842,fuchsia:16711935,gainsboro:14474460,ghostwhite:16316671,gold:16766720,goldenrod:14329120,gray:8421504,green:32768,greenyellow:11403055,grey:8421504,honeydew:15794160,hotpink:16738740,indianred:13458524,indigo:4915330,ivory:16777200,khaki:15787660,lavender:15132410,lavenderblush:16773365,lawngreen:8190976,lemonchiffon:16775885,lightblue:11393254,lightcoral:15761536,lightcyan:14745599,lightgoldenrodyellow:16448210,lightgray:13882323,lightgreen:9498256,lightgrey:13882323,lightpink:16758465,lightsalmon:16752762,lightseagreen:2142890,lightskyblue:8900346,lightslategray:7833753,lightslategrey:7833753,lightsteelblue:11584734,lightyellow:16777184,lime:65280,limegreen:3329330,linen:16445670,magenta:16711935,maroon:8388608,mediumaquamarine:6737322,mediumblue:205,mediumorchid:12211667,mediumpurple:9662683,mediumseagreen:3978097,mediumslateblue:8087790,mediumspringgreen:64154,mediumturquoise:4772300,mediumvioletred:13047173,midnightblue:1644912,mintcream:16121850,mistyrose:16770273,moccasin:16770229,navajowhite:16768685,navy:128,oldlace:16643558,olive:8421376,olivedrab:7048739,orange:16753920,orangered:16729344,orchid:14315734,palegoldenrod:15657130,palegreen:10025880,paleturquoise:11529966,palevioletred:14381203,papayawhip:16773077,peachpuff:16767673,peru:13468991,pink:16761035,plum:14524637,powderblue:11591910,purple:8388736,rebeccapurple:6697881,red:16711680,rosybrown:12357519,royalblue:4286945,saddlebrown:9127187,salmon:16416882,sandybrown:16032864,seagreen:3050327,seashell:16774638,sienna:10506797,silver:12632256,skyblue:8900331,slateblue:6970061,slategray:7372944,slategrey:7372944,snow:16775930,springgreen:65407,steelblue:4620980,tan:13808780,teal:32896,thistle:14204888,tomato:16737095,turquoise:4251856,violet:15631086,wheat:16113331,white:16777215,whitesmoke:16119285,yellow:16776960,yellowgreen:10145074},Fi={h:0,s:0,l:0},na={h:0,s:0,l:0};function zo(t,e,n){if(n<0)n+=1;if(n>1)n-=1;if(n<.16666666666666666)return t+(e-t)*6*n;if(n<.5)return e;if(n<.6666666666666666)return t+(e-t)*6*(.6666666666666666-n);return t}class ae{constructor(t,e,n){return this.isColor=!0,this.r=1,this.g=1,this.b=1,this.set(t,e,n)}set(t,e,n){if(e===void 0&&n===void 0){let i=t;if(i&&i.isColor)this.copy(i);else if(typeof i==="number")this.setHex(i);else if(typeof i==="string")this.setStyle(i)}else this.setRGB(t,e,n);return this}setScalar(t){return this.r=t,this.g=t,this.b=t,this}setHex(t,e="srgb"){return t=Math.floor(t),this.r=(t>>16&255)/255,this.g=(t>>8&255)/255,this.b=(t&255)/255,Se.colorSpaceToWorking(this,e),this}setRGB(t,e,n,i=Se.workingColorSpace){return this.r=t,this.g=e,this.b=n,Se.colorSpaceToWorking(this,i),this}setHSL(t,e,n,i=Se.workingColorSpace){if(t=Jf(t,1),e=_e(e,0,1),n=_e(n,0,1),e===0)this.r=this.g=this.b=n;else{let s=n<=.5?n*(1+e):n+e-n*e,r=2*n-s;this.r=zo(r,s,t+.3333333333333333),this.g=zo(r,s,t),this.b=zo(r,s,t-.3333333333333333)}return Se.colorSpaceToWorking(this,i),this}setStyle(t,e="srgb"){function n(s){if(s===void 0)return;if(parseFloat(s)<1)te("Color: Alpha component of "+t+" will be ignored.")}let i;if(i=/^(\w+)\(([^\)]*)\)/.exec(t)){let s,r=i[1],a=i[2];switch(r){case"rgb":case"rgba":if(s=/^\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*(?:,\s*(\d+(?:\.\d+)?|\.\d+)\s*)?$/.exec(a))return n(s[4]),this.setRGB(Math.min(255,parseInt(s[1],10))/255,Math.min(255,parseInt(s[2],10))/255,Math.min(255,parseInt(s[3],10))/255,e);if(s=/^\s*(\d+(?:\.\d+)?|\.\d+)\%\s*,\s*(\d+(?:\.\d+)?|\.\d+)\%\s*,\s*(\d+(?:\.\d+)?|\.\d+)\%\s*(?:,\s*(\d+(?:\.\d+)?|\.\d+)\s*)?$/.exec(a))return n(s[4]),this.setRGB(Math.min(100,parseFloat(s[1]))/100,Math.min(100,parseFloat(s[2]))/100,Math.min(100,parseFloat(s[3]))/100,e);break;case"hsl":case"hsla":if(s=/^\s*([+-]?(?:\d+(?:\.\d+)?|\.\d+))\s*,\s*(\d+(?:\.\d+)?|\.\d+)\%\s*,\s*(\d+(?:\.\d+)?|\.\d+)\%\s*(?:,\s*(\d+(?:\.\d+)?|\.\d+)\s*)?$/.exec(a))return n(s[4]),this.setHSL(parseFloat(s[1])/360,parseFloat(s[2])/100,parseFloat(s[3])/100,e);break;default:te("Color: Unknown color model "+t)}}else if(i=/^\#([A-Fa-f\d]+)$/.exec(t)){let s=i[1],r=s.length;if(r===3)return this.setRGB(parseInt(s.charAt(0),16)/15,parseInt(s.charAt(1),16)/15,parseInt(s.charAt(2),16)/15,e);else if(r===6)return this.setHex(parseInt(s,16),e);else te("Color: Invalid hex color "+t)}else if(t&&t.length>0)return this.setColorName(t,e);return this}setColorName(t,e="srgb"){let n=td[t.toLowerCase()];if(n!==void 0)this.setHex(n,e);else te("Color: Unknown color "+t);return this}clone(){return new this.constructor(this.r,this.g,this.b)}copy(t){return this.r=t.r,this.g=t.g,this.b=t.b,this}copySRGBToLinear(t){return this.r=wi(t.r),this.g=wi(t.g),this.b=wi(t.b),this}copyLinearToSRGB(t){return this.r=Os(t.r),this.g=Os(t.g),this.b=Os(t.b),this}convertSRGBToLinear(){return this.copySRGBToLinear(this),this}convertLinearToSRGB(){return this.copyLinearToSRGB(this),this}getHex(t="srgb"){return Se.workingToColorSpace(_n.copy(this),t),Math.round(_e(_n.r*255,0,255))*65536+Math.round(_e(_n.g*255,0,255))*256+Math.round(_e(_n.b*255,0,255))}getHexString(t="srgb"){return("000000"+this.getHex(t).toString(16)).slice(-6)}getHSL(t,e=Se.workingColorSpace){Se.workingToColorSpace(_n.copy(this),e);let{r:n,g:i,b:s}=_n,r=Math.max(n,i,s),a=Math.min(n,i,s),o,l,c=(a+r)/2;if(a===r)o=0,l=0;else{let u=r-a;switch(l=c<=.5?u/(r+a):u/(2-r-a),r){case n:o=(i-s)/u+(i<s?6:0);break;case i:o=(s-n)/u+2;break;case s:o=(n-i)/u+4;break}o/=6}return t.h=o,t.s=l,t.l=c,t}getRGB(t,e=Se.workingColorSpace){return Se.workingToColorSpace(_n.copy(this),e),t.r=_n.r,t.g=_n.g,t.b=_n.b,t}getStyle(t="srgb"){Se.workingToColorSpace(_n.copy(this),t);let{r:e,g:n,b:i}=_n;if(t!=="srgb")return`color(${t} ${e.toFixed(3)} ${n.toFixed(3)} ${i.toFixed(3)})`;return`rgb(${Math.round(e*255)},${Math.round(n*255)},${Math.round(i*255)})`}offsetHSL(t,e,n){return this.getHSL(Fi),this.setHSL(Fi.h+t,Fi.s+e,Fi.l+n)}add(t){return this.r+=t.r,this.g+=t.g,this.b+=t.b,this}addColors(t,e){return this.r=t.r+e.r,this.g=t.g+e.g,this.b=t.b+e.b,this}addScalar(t){return this.r+=t,this.g+=t,this.b+=t,this}sub(t){return this.r=Math.max(0,this.r-t.r),this.g=Math.max(0,this.g-t.g),this.b=Math.max(0,this.b-t.b),this}multiply(t){return this.r*=t.r,this.g*=t.g,this.b*=t.b,this}multiplyScalar(t){return this.r*=t,this.g*=t,this.b*=t,this}lerp(t,e){return this.r+=(t.r-this.r)*e,this.g+=(t.g-this.g)*e,this.b+=(t.b-this.b)*e,this}lerpColors(t,e,n){return this.r=t.r+(e.r-t.r)*n,this.g=t.g+(e.g-t.g)*n,this.b=t.b+(e.b-t.b)*n,this}lerpHSL(t,e){this.getHSL(Fi),t.getHSL(na);let n=No(Fi.h,na.h,e),i=No(Fi.s,na.s,e),s=No(Fi.l,na.l,e);return this.setHSL(n,i,s),this}setFromVector3(t){return this.r=t.x,this.g=t.y,this.b=t.z,this}applyMatrix3(t){let e=this.r,n=this.g,i=this.b,s=t.elements;return this.r=s[0]*e+s[3]*n+s[6]*i,this.g=s[1]*e+s[4]*n+s[7]*i,this.b=s[2]*e+s[5]*n+s[8]*i,this}equals(t){return t.r===this.r&&t.g===this.g&&t.b===this.b}fromArray(t,e=0){return this.r=t[e],this.g=t[e+1],this.b=t[e+2],this}toArray(t=[],e=0){return t[e]=this.r,t[e+1]=this.g,t[e+2]=this.b,t}fromBufferAttribute(t,e){return this.r=t.getX(e),this.g=t.getY(e),this.b=t.getZ(e),this}toJSON(){return this.getHex()}*[Symbol.iterator](){yield this.r,yield this.g,yield this.b}}var _n=new ae;ae.NAMES=td;class Rr{constructor(t,e=1,n=1e3){this.isFog=!0,this.name="",this.color=new ae(t),this.near=e,this.far=n}clone(){return new Rr(this.color,this.near,this.far)}toJSON(){return{type:"Fog",name:this.name,color:this.color.getHex(),near:this.near,far:this.far}}}class ls extends cn{constructor(){if(super(),this.isScene=!0,this.type="Scene",this.background=null,this.environment=null,this.fog=null,this.backgroundBlurriness=0,this.backgroundIntensity=1,this.backgroundRotation=new Un,this.environmentIntensity=1,this.environmentRotation=new Un,this.overrideMaterial=null,typeof __THREE_DEVTOOLS__<"u")__THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe",{detail:this}))}copy(t,e){return super.copy(t,e),this.background=t.background!==null?t.background.clone():null,this.environment=t.environment!==null?t.environment.clone():null,this.fog=t.fog!==null?t.fog.clone():null,this.backgroundBlurriness=t.backgroundBlurriness,this.backgroundIntensity=t.backgroundIntensity,this.backgroundRotation.copy(t.backgroundRotation),this.environmentIntensity=t.environmentIntensity,this.environmentRotation.copy(t.environmentRotation),this.overrideMaterial=t.overrideMaterial!==null?t.overrideMaterial.clone():null,this.matrixAutoUpdate=t.matrixAutoUpdate,this}toJSON(t){let e=super.toJSON(t);if(this.fog!==null)e.object.fog=this.fog.toJSON();return e.object.backgroundBlurriness=this.backgroundBlurriness,e.object.backgroundIntensity=this.backgroundIntensity,e.object.backgroundRotation=this.backgroundRotation.toArray(),e.object.environmentIntensity=this.environmentIntensity,e.object.environmentRotation=this.environmentRotation.toArray(),e}}var ei=new B,Si=new B,ko=new B,bi=new B,ws=new B,As=new B,Lh=new B,Go=new B,Ho=new B,Vo=new B,Wo=new Ye,Xo=new Ye,qo=new Ye;class Vn{constructor(t=new B,e=new B,n=new B){this.a=t,this.b=e,this.c=n}static getNormal(t,e,n,i){i.subVectors(n,e),ei.subVectors(t,e),i.cross(ei);let s=i.lengthSq();if(s>0)return i.multiplyScalar(1/Math.sqrt(s));return i.set(0,0,0)}static getBarycoord(t,e,n,i,s){ei.subVectors(i,e),Si.subVectors(n,e),ko.subVectors(t,e);let r=ei.dot(ei),a=ei.dot(Si),o=ei.dot(ko),l=Si.dot(Si),c=Si.dot(ko),u=r*l-a*a;if(u===0)return s.set(0,0,0),null;let d=1/u,h=(l*o-a*c)*d,f=(r*c-a*o)*d;return s.set(1-h-f,f,h)}static containsPoint(t,e,n,i){if(this.getBarycoord(t,e,n,i,bi)===null)return!1;return bi.x>=0&&bi.y>=0&&bi.x+bi.y<=1}static getInterpolation(t,e,n,i,s,r,a,o){if(this.getBarycoord(t,e,n,i,bi)===null){if(o.x=0,o.y=0,"z"in o)o.z=0;if("w"in o)o.w=0;return null}return o.setScalar(0),o.addScaledVector(s,bi.x),o.addScaledVector(r,bi.y),o.addScaledVector(a,bi.z),o}static getInterpolatedAttribute(t,e,n,i,s,r){return Wo.setScalar(0),Xo.setScalar(0),qo.setScalar(0),Wo.fromBufferAttribute(t,e),Xo.fromBufferAttribute(t,n),qo.fromBufferAttribute(t,i),r.setScalar(0),r.addScaledVector(Wo,s.x),r.addScaledVector(Xo,s.y),r.addScaledVector(qo,s.z),r}static isFrontFacing(t,e,n,i){return ei.subVectors(n,e),Si.subVectors(t,e),ei.cross(Si).dot(i)<0}set(t,e,n){return this.a.copy(t),this.b.copy(e),this.c.copy(n),this}setFromPointsAndIndices(t,e,n,i){return this.a.copy(t[e]),this.b.copy(t[n]),this.c.copy(t[i]),this}setFromAttributeAndIndices(t,e,n,i){return this.a.fromBufferAttribute(t,e),this.b.fromBufferAttribute(t,n),this.c.fromBufferAttribute(t,i),this}clone(){return new this.constructor().copy(this)}copy(t){return this.a.copy(t.a),this.b.copy(t.b),this.c.copy(t.c),this}getArea(){return ei.subVectors(this.c,this.b),Si.subVectors(this.a,this.b),ei.cross(Si).length()*.5}getMidpoint(t){return t.addVectors(this.a,this.b).add(this.c).multiplyScalar(.3333333333333333)}getNormal(t){return Vn.getNormal(this.a,this.b,this.c,t)}getPlane(t){return t.setFromCoplanarPoints(this.a,this.b,this.c)}getBarycoord(t,e){return Vn.getBarycoord(t,this.a,this.b,this.c,e)}getInterpolation(t,e,n,i,s){return Vn.getInterpolation(t,this.a,this.b,this.c,e,n,i,s)}containsPoint(t){return Vn.containsPoint(t,this.a,this.b,this.c)}isFrontFacing(t){return Vn.isFrontFacing(this.a,this.b,this.c,t)}intersectsBox(t){return t.intersectsTriangle(this)}closestPointToPoint(t,e){let n=this.a,i=this.b,s=this.c,r,a;ws.subVectors(i,n),As.subVectors(s,n),Go.subVectors(t,n);let o=ws.dot(Go),l=As.dot(Go);if(o<=0&&l<=0)return e.copy(n);Ho.subVectors(t,i);let c=ws.dot(Ho),u=As.dot(Ho);if(c>=0&&u<=c)return e.copy(i);let d=o*u-c*l;if(d<=0&&o>=0&&c<=0&&o-c>0)return r=o/(o-c),e.copy(n).addScaledVector(ws,r);Vo.subVectors(t,s);let h=ws.dot(Vo),f=As.dot(Vo);if(f>=0&&h<=f)return e.copy(s);let g=h*l-o*f;if(g<=0&&l>=0&&f<=0)return a=l/(l-f),e.copy(n).addScaledVector(As,a);let S=c*f-h*u;if(S<=0&&u-c>=0&&h-f>=0)return Lh.subVectors(s,i),a=(u-c)/(u-c+(h-f)),e.copy(i).addScaledVector(Lh,a);let p=1/(S+g+d);return r=g*p,a=d*p,e.copy(n).addScaledVector(ws,r).addScaledVector(As,a)}equals(t){return t.a.equals(this.a)&&t.b.equals(this.b)&&t.c.equals(this.c)}}class Ii{constructor(t=new B(1/0,1/0,1/0),e=new B(-1/0,-1/0,-1/0)){this.isBox3=!0,this.min=t,this.max=e}set(t,e){return this.min.copy(t),this.max.copy(e),this}setFromArray(t){this.makeEmpty();for(let e=0,n=t.length;e<n;e+=3)this.expandByPoint(ni.fromArray(t,e));return this}setFromBufferAttribute(t){this.makeEmpty();for(let e=0,n=t.count;e<n;e++)this.expandByPoint(ni.fromBufferAttribute(t,e));return this}setFromPoints(t){this.makeEmpty();for(let e=0,n=t.length;e<n;e++)this.expandByPoint(t[e]);return this}setFromCenterAndSize(t,e){let n=ni.copy(e).multiplyScalar(.5);return this.min.copy(t).sub(n),this.max.copy(t).add(n),this}setFromObject(t,e=!1){return this.makeEmpty(),this.expandByObject(t,e)}clone(){return new this.constructor().copy(this)}copy(t){return this.min.copy(t.min),this.max.copy(t.max),this}makeEmpty(){return this.min.x=this.min.y=this.min.z=1/0,this.max.x=this.max.y=this.max.z=-1/0,this}isEmpty(){return this.max.x<this.min.x||this.max.y<this.min.y||this.max.z<this.min.z}getCenter(t){return this.isEmpty()?t.set(0,0,0):t.addVectors(this.min,this.max).multiplyScalar(.5)}getSize(t){return this.isEmpty()?t.set(0,0,0):t.subVectors(this.max,this.min)}expandByPoint(t){return this.min.min(t),this.max.max(t),this}expandByVector(t){return this.min.sub(t),this.max.add(t),this}expandByScalar(t){return this.min.addScalar(-t),this.max.addScalar(t),this}expandByObject(t,e=!1){t.updateWorldMatrix(!1,!1);let n=t.geometry;if(n!==void 0){let s=n.getAttribute("position");if(e===!0&&s!==void 0&&t.isInstancedMesh!==!0&&t.isBatchedMesh!==!0)for(let r=0,a=s.count;r<a;r++){if(t.isMesh===!0)t.getVertexPosition(r,ni);else ni.fromBufferAttribute(s,r);ni.applyMatrix4(t.matrixWorld),this.expandByPoint(ni)}else{if(t.boundingBox!==void 0){if(t.boundingBox===null)t.computeBoundingBox();ia.copy(t.boundingBox)}else{if(n.boundingBox===null)n.computeBoundingBox();ia.copy(n.boundingBox)}ia.applyMatrix4(t.matrixWorld),this.union(ia)}}let i=t.children;for(let s=0,r=i.length;s<r;s++)this.expandByObject(i[s],e);return this}containsPoint(t){return t.x>=this.min.x&&t.x<=this.max.x&&t.y>=this.min.y&&t.y<=this.max.y&&t.z>=this.min.z&&t.z<=this.max.z}containsBox(t){return this.min.x<=t.min.x&&t.max.x<=this.max.x&&this.min.y<=t.min.y&&t.max.y<=this.max.y&&this.min.z<=t.min.z&&t.max.z<=this.max.z}getParameter(t,e){return e.set((t.x-this.min.x)/(this.max.x-this.min.x),(t.y-this.min.y)/(this.max.y-this.min.y),(t.z-this.min.z)/(this.max.z-this.min.z))}intersectsBox(t){return t.max.x>=this.min.x&&t.min.x<=this.max.x&&t.max.y>=this.min.y&&t.min.y<=this.max.y&&t.max.z>=this.min.z&&t.min.z<=this.max.z}intersectsSphere(t){return this.clampPoint(t.center,ni),ni.distanceToSquared(t.center)<=t.radius*t.radius}intersectsPlane(t){let e,n;if(t.normal.x>0)e=t.normal.x*this.min.x,n=t.normal.x*this.max.x;else e=t.normal.x*this.max.x,n=t.normal.x*this.min.x;if(t.normal.y>0)e+=t.normal.y*this.min.y,n+=t.normal.y*this.max.y;else e+=t.normal.y*this.max.y,n+=t.normal.y*this.min.y;if(t.normal.z>0)e+=t.normal.z*this.min.z,n+=t.normal.z*this.max.z;else e+=t.normal.z*this.max.z,n+=t.normal.z*this.min.z;return e<=-t.constant&&n>=-t.constant}intersectsTriangle(t){if(this.isEmpty())return!1;this.getCenter(or),sa.subVectors(this.max,or),Rs.subVectors(t.a,or),Cs.subVectors(t.b,or),Is.subVectors(t.c,or),Oi.subVectors(Cs,Rs),Bi.subVectors(Is,Cs),Ki.subVectors(Rs,Is);let e=[0,-Oi.z,Oi.y,0,-Bi.z,Bi.y,0,-Ki.z,Ki.y,Oi.z,0,-Oi.x,Bi.z,0,-Bi.x,Ki.z,0,-Ki.x,-Oi.y,Oi.x,0,-Bi.y,Bi.x,0,-Ki.y,Ki.x,0];if(!Yo(e,Rs,Cs,Is,sa))return!1;if(e=[1,0,0,0,1,0,0,0,1],!Yo(e,Rs,Cs,Is,sa))return!1;return ra.crossVectors(Oi,Bi),e=[ra.x,ra.y,ra.z],Yo(e,Rs,Cs,Is,sa)}clampPoint(t,e){return e.copy(t).clamp(this.min,this.max)}distanceToPoint(t){return this.clampPoint(t,ni).distanceTo(t)}getBoundingSphere(t){if(this.isEmpty())t.makeEmpty();else this.getCenter(t.center),t.radius=this.getSize(ni).length()*.5;return t}intersect(t){if(this.min.max(t.min),this.max.min(t.max),this.isEmpty())this.makeEmpty();return this}union(t){return this.min.min(t.min),this.max.max(t.max),this}applyMatrix4(t){if(this.isEmpty())return this;return Ei[0].set(this.min.x,this.min.y,this.min.z).applyMatrix4(t),Ei[1].set(this.min.x,this.min.y,this.max.z).applyMatrix4(t),Ei[2].set(this.min.x,this.max.y,this.min.z).applyMatrix4(t),Ei[3].set(this.min.x,this.max.y,this.max.z).applyMatrix4(t),Ei[4].set(this.max.x,this.min.y,this.min.z).applyMatrix4(t),Ei[5].set(this.max.x,this.min.y,this.max.z).applyMatrix4(t),Ei[6].set(this.max.x,this.max.y,this.min.z).applyMatrix4(t),Ei[7].set(this.max.x,this.max.y,this.max.z).applyMatrix4(t),this.setFromPoints(Ei),this}translate(t){return this.min.add(t),this.max.add(t),this}equals(t){return t.min.equals(this.min)&&t.max.equals(this.max)}toJSON(){return{min:this.min.toArray(),max:this.max.toArray()}}fromJSON(t){return this.min.fromArray(t.min),this.max.fromArray(t.max),this}}var Ei=[new B,new B,new B,new B,new B,new B,new B,new B],ni=new B,ia=new Ii,Rs=new B,Cs=new B,Is=new B,Oi=new B,Bi=new B,Ki=new B,or=new B,sa=new B,ra=new B,Qi=new B;function Yo(t,e,n,i,s){for(let r=0,a=t.length-3;r<=a;r+=3){Qi.fromArray(t,r);let o=s.x*Math.abs(Qi.x)+s.y*Math.abs(Qi.y)+s.z*Math.abs(Qi.z),l=e.dot(Qi),c=n.dot(Qi),u=i.dot(Qi);if(Math.max(-Math.max(l,c,u),Math.min(l,c,u))>o)return!1}return!0}var tn=new B,aa=new bt,lp=0;class Sn extends Ci{constructor(t,e,n=!1){if(super(),Array.isArray(t))throw TypeError("THREE.BufferAttribute: array should be a Typed Array.");this.isBufferAttribute=!0,Object.defineProperty(this,"id",{value:lp++}),this.name="",this.array=t,this.itemSize=e,this.count=t!==void 0?t.length/e:0,this.normalized=n,this.usage=35044,this.updateRanges=[],this.gpuType=1015,this.version=0,this._normalizationScale=t!==void 0?cc(t):void 0}onUploadCallback(){}set needsUpdate(t){if(t===!0)this.version++}setUsage(t){return this.usage=t,this}addUpdateRange(t,e){this.updateRanges.push({start:t,count:e})}clearUpdateRanges(){this.updateRanges.length=0}copy(t){return this.name=t.name,this.array=new t.array.constructor(t.array),this.itemSize=t.itemSize,this.count=t.count,this.normalized=t.normalized,this.usage=t.usage,this.gpuType=t.gpuType,this._normalizationScale=t._normalizationScale,this}copyAt(t,e,n){t*=this.itemSize,n*=e.itemSize;for(let i=0,s=this.itemSize;i<s;i++)this.array[t+i]=e.array[n+i];return this}copyArray(t){return this.array.set(t),this}applyMatrix3(t){if(this.itemSize===2)for(let e=0,n=this.count;e<n;e++)aa.fromBufferAttribute(this,e),aa.applyMatrix3(t),this.setXY(e,aa.x,aa.y);else if(this.itemSize===3)for(let e=0,n=this.count;e<n;e++)tn.fromBufferAttribute(this,e),tn.applyMatrix3(t),this.setXYZ(e,tn.x,tn.y,tn.z);return this}applyMatrix4(t){for(let e=0,n=this.count;e<n;e++)tn.fromBufferAttribute(this,e),tn.applyMatrix4(t),this.setXYZ(e,tn.x,tn.y,tn.z);return this}applyNormalMatrix(t){for(let e=0,n=this.count;e<n;e++)tn.fromBufferAttribute(this,e),tn.applyNormalMatrix(t),this.setXYZ(e,tn.x,tn.y,tn.z);return this}transformDirection(t){for(let e=0,n=this.count;e<n;e++)tn.fromBufferAttribute(this,e),tn.transformDirection(t),this.setXYZ(e,tn.x,tn.y,tn.z);return this}set(t,e=0){return this.array.set(t,e),this}getComponent(t,e){let n=this.array[t*this.itemSize+e];if(this.normalized)n=this._denormalize(n);return n}setComponent(t,e,n){if(this.normalized)n=this._normalize(n);return this.array[t*this.itemSize+e]=n,this}getX(t){let e=this.array[t*this.itemSize];if(this.normalized)e=this._denormalize(e);return e}setX(t,e){if(this.normalized)e=this._normalize(e);return this.array[t*this.itemSize]=e,this}getY(t){let e=this.array[t*this.itemSize+1];if(this.normalized)e=this._denormalize(e);return e}setY(t,e){if(this.normalized)e=this._normalize(e);return this.array[t*this.itemSize+1]=e,this}getZ(t){let e=this.array[t*this.itemSize+2];if(this.normalized)e=this._denormalize(e);return e}setZ(t,e){if(this.normalized)e=this._normalize(e);return this.array[t*this.itemSize+2]=e,this}getW(t){let e=this.array[t*this.itemSize+3];if(this.normalized)e=this._denormalize(e);return e}setW(t,e){if(this.normalized)e=this._normalize(e);return this.array[t*this.itemSize+3]=e,this}setXY(t,e,n){if(t*=this.itemSize,this.normalized)e=this._normalize(e),n=this._normalize(n);return this.array[t+0]=e,this.array[t+1]=n,this}setXYZ(t,e,n,i){if(t*=this.itemSize,this.normalized)e=this._normalize(e),n=this._normalize(n),i=this._normalize(i);return this.array[t+0]=e,this.array[t+1]=n,this.array[t+2]=i,this}setXYZW(t,e,n,i,s){if(t*=this.itemSize,this.normalized)e=this._normalize(e),n=this._normalize(n),i=this._normalize(i),s=this._normalize(s);return this.array[t+0]=e,this.array[t+1]=n,this.array[t+2]=i,this.array[t+3]=s,this}onUpload(t){return this.onUploadCallback=t,this}clone(){return new this.constructor(this.array,this.itemSize).copy(this)}toJSON(){let t={itemSize:this.itemSize,type:this.array.constructor.name,array:Array.from(this.array),normalized:this.normalized};return t.name=this.name,t.usage=this.usage,t.gpuType=this.gpuType,t}dispose(){this.dispatchEvent({type:"dispose"})}_denormalize(t){let e=this._normalizationScale;return e!==void 0?Math.max(t/e,-1):$f(t,this.array)}_normalize(t){let e=this._normalizationScale;return e!==void 0?Math.round(t*e):Kf(t,this.array)}}class Ha extends Sn{constructor(t,e,n){super(new Uint16Array(t),e,n)}}class Va extends Sn{constructor(t,e,n){super(new Uint32Array(t),e,n)}}class en extends Sn{constructor(t,e,n){super(new Float32Array(t),e,n)}}var cp=new Ii,lr=new B,Zo=new B;class Wi{constructor(t=new B,e=-1){this.isSphere=!0,this.center=t,this.radius=e}set(t,e){return this.center.copy(t),this.radius=e,this}setFromPoints(t,e){let n=this.center;if(e!==void 0)n.copy(e);else cp.setFromPoints(t).getCenter(n);let i=0;for(let s=0,r=t.length;s<r;s++)i=Math.max(i,n.distanceToSquared(t[s]));return this.radius=Math.sqrt(i),this}copy(t){return this.center.copy(t.center),this.radius=t.radius,this}isEmpty(){return this.radius<0}makeEmpty(){return this.center.set(0,0,0),this.radius=-1,this}containsPoint(t){return t.distanceToSquared(this.center)<=this.radius*this.radius}distanceToPoint(t){return t.distanceTo(this.center)-this.radius}intersectsSphere(t){let e=this.radius+t.radius;return t.center.distanceToSquared(this.center)<=e*e}intersectsBox(t){return t.intersectsSphere(this)}intersectsPlane(t){return Math.abs(t.distanceToPoint(this.center))<=this.radius}clampPoint(t,e){let n=this.center.distanceToSquared(t);if(e.copy(t),n>this.radius*this.radius)e.sub(this.center).normalize(),e.multiplyScalar(this.radius).add(this.center);return e}getBoundingBox(t){if(this.isEmpty())return t.makeEmpty(),t;return t.set(this.center,this.center),t.expandByScalar(this.radius),t}applyMatrix4(t){return this.center.applyMatrix4(t),this.radius=this.radius*t.getMaxScaleOnAxis(),this}translate(t){return this.center.add(t),this}expandByPoint(t){if(this.isEmpty())return this.center.copy(t),this.radius=0,this;lr.subVectors(t,this.center);let e=lr.lengthSq();if(e>this.radius*this.radius){let n=Math.sqrt(e),i=(n-this.radius)*.5;this.center.addScaledVector(lr,i/n),this.radius+=i}return this}union(t){if(t.isEmpty())return this;if(this.isEmpty())return this.copy(t),this;if(this.center.equals(t.center)===!0)this.radius=Math.max(this.radius,t.radius);else Zo.subVectors(t.center,this.center).setLength(t.radius),this.expandByPoint(lr.copy(t.center).add(Zo)),this.expandByPoint(lr.copy(t.center).sub(Zo));return this}equals(t){return t.center.equals(this.center)&&t.radius===this.radius}clone(){return new this.constructor().copy(this)}toJSON(){return{radius:this.radius,center:this.center.toArray()}}fromJSON(t){return this.radius=t.radius,this.center.fromArray(t.center),this}}var hp=0,Hn=new Re,Jo=new cn,Ps=new B,Dn=new Ii,cr=new Ii,ln=new B;class pn extends Ci{constructor(){super(),this.isBufferGeometry=!0,Object.defineProperty(this,"id",{value:hp++}),this.uuid=Ys(),this.name="",this.type="BufferGeometry",this.index=null,this.indirect=null,this.indirectOffset=0,this.attributes={},this.morphAttributes={},this.morphTargetsRelative=!1,this.groups=[],this.boundingBox=null,this.boundingSphere=null,this.drawRange={start:0,count:1/0},this.userData={},this._transformed=!1}getIndex(){return this.index}setIndex(t){if(Array.isArray(t))this.index=new(Yf(t)?Va:Ha)(t,1);else this.index=t;return this}setIndirect(t,e=0){return this.indirect=t,this.indirectOffset=e,this}getIndirect(){return this.indirect}getAttribute(t){return this.attributes[t]}setAttribute(t,e){return this.attributes[t]=e,this}deleteAttribute(t){return delete this.attributes[t],this}hasAttribute(t){return this.attributes[t]!==void 0}addGroup(t,e,n=0){this.groups.push({start:t,count:e,materialIndex:n})}clearGroups(){this.groups=[]}setDrawRange(t,e){this.drawRange.start=t,this.drawRange.count=e}applyMatrix4(t){let e=this.attributes.position;if(e!==void 0)e.applyMatrix4(t),e.needsUpdate=!0;let n=this.attributes.normal;if(n!==void 0){let s=new oe().getNormalMatrix(t);n.applyNormalMatrix(s),n.needsUpdate=!0}let i=this.attributes.tangent;if(i!==void 0)i.transformDirection(t),i.needsUpdate=!0;if(this.boundingBox!==null)this.computeBoundingBox();if(this.boundingSphere!==null)this.computeBoundingSphere();return this._transformed=!0,this}applyQuaternion(t){return Hn.makeRotationFromQuaternion(t),this.applyMatrix4(Hn),this}rotateX(t){return Hn.makeRotationX(t),this.applyMatrix4(Hn),this}rotateY(t){return Hn.makeRotationY(t),this.applyMatrix4(Hn),this}rotateZ(t){return Hn.makeRotationZ(t),this.applyMatrix4(Hn),this}translate(t,e,n){return Hn.makeTranslation(t,e,n),this.applyMatrix4(Hn),this}scale(t,e,n){return Hn.makeScale(t,e,n),this.applyMatrix4(Hn),this}lookAt(t){return Jo.lookAt(t),Jo.updateMatrix(),this.applyMatrix4(Jo.matrix),this}center(){return this.computeBoundingBox(),this.boundingBox.getCenter(Ps).negate(),this.translate(Ps.x,Ps.y,Ps.z),this}setFromPoints(t){let e=this.getAttribute("position");if(e===void 0){let n=[];for(let i=0,s=t.length;i<s;i++){let r=t[i];n.push(r.x,r.y,r.z||0)}this.setAttribute("position",new en(n,3))}else{let n=Math.min(t.length,e.count);for(let i=0;i<n;i++){let s=t[i];e.setXYZ(i,s.x,s.y,s.z||0)}if(t.length>e.count)te("BufferGeometry: Buffer size too small for points data. Use .dispose() and create a new geometry.");e.needsUpdate=!0}return this}computeBoundingBox(){if(this.boundingBox===null)this.boundingBox=new Ii;let t=this.attributes.position,e=this.morphAttributes.position;if(t&&t.isGLBufferAttribute){ee("BufferGeometry.computeBoundingBox(): GLBufferAttribute requires a manual bounding box.",this),this.boundingBox.set(new B(-1/0,-1/0,-1/0),new B(1/0,1/0,1/0));return}if(t!==void 0){if(this.boundingBox.setFromBufferAttribute(t),e)for(let n=0,i=e.length;n<i;n++){let s=e[n];if(Dn.setFromBufferAttribute(s),this.morphTargetsRelative)ln.addVectors(this.boundingBox.min,Dn.min),this.boundingBox.expandByPoint(ln),ln.addVectors(this.boundingBox.max,Dn.max),this.boundingBox.expandByPoint(ln);else this.boundingBox.expandByPoint(Dn.min),this.boundingBox.expandByPoint(Dn.max)}}else this.boundingBox.makeEmpty();if(isNaN(this.boundingBox.min.x)||isNaN(this.boundingBox.min.y)||isNaN(this.boundingBox.min.z))ee('BufferGeometry.computeBoundingBox(): Computed min/max have NaN values. The "position" attribute is likely to have NaN values.',this)}computeBoundingSphere(){if(this.boundingSphere===null)this.boundingSphere=new Wi;let t=this.attributes.position,e=this.morphAttributes.position;if(t&&t.isGLBufferAttribute){ee("BufferGeometry.computeBoundingSphere(): GLBufferAttribute requires a manual bounding sphere.",this),this.boundingSphere.set(new B,1/0);return}if(t){let n=this.boundingSphere.center;if(Dn.setFromBufferAttribute(t),e)for(let s=0,r=e.length;s<r;s++){let a=e[s];if(cr.setFromBufferAttribute(a),this.morphTargetsRelative)ln.addVectors(Dn.min,cr.min),Dn.expandByPoint(ln),ln.addVectors(Dn.max,cr.max),Dn.expandByPoint(ln);else Dn.expandByPoint(cr.min),Dn.expandByPoint(cr.max)}Dn.getCenter(n);let i=0;for(let s=0,r=t.count;s<r;s++)ln.fromBufferAttribute(t,s),i=Math.max(i,n.distanceToSquared(ln));if(e)for(let s=0,r=e.length;s<r;s++){let a=e[s],o=this.morphTargetsRelative;for(let l=0,c=a.count;l<c;l++){if(ln.fromBufferAttribute(a,l),o)Ps.fromBufferAttribute(t,l),ln.add(Ps);i=Math.max(i,n.distanceToSquared(ln))}}if(this.boundingSphere.radius=Math.sqrt(i),isNaN(this.boundingSphere.radius))ee('BufferGeometry.computeBoundingSphere(): Computed radius is NaN. The "position" attribute is likely to have NaN values.',this)}}computeTangents(){let t=this.index,e=this.attributes;if(t===null||e.position===void 0||e.normal===void 0||e.uv===void 0){ee("BufferGeometry: .computeTangents() failed. Missing required attributes (index, position, normal or uv)");return}let{position:n,normal:i,uv:s}=e,r=this.getAttribute("tangent");if(r===void 0||r.count!==n.count)r=new Sn(new Float32Array(4*n.count),4),this.setAttribute("tangent",r);let a=[],o=[],l=new Uint8Array(n.count);for(let M=0;M<n.count;M++)a[M]=new B,o[M]=new B;let c=new B,u=new B,d=new B,h=new bt,f=new bt,g=new bt,S=new B,p=new B;function m(M,P,V){l[M]=l[P]=l[V]=1,c.fromBufferAttribute(n,M),u.fromBufferAttribute(n,P),d.fromBufferAttribute(n,V),h.fromBufferAttribute(s,M),f.fromBufferAttribute(s,P),g.fromBufferAttribute(s,V),u.sub(c),d.sub(c),f.sub(h),g.sub(h);let N=1/(f.x*g.y-g.x*f.y);if(!isFinite(N))return;S.copy(u).multiplyScalar(g.y).addScaledVector(d,-f.y).multiplyScalar(N),p.copy(d).multiplyScalar(f.x).addScaledVector(u,-g.x).multiplyScalar(N),a[M].add(S),a[P].add(S),a[V].add(S),o[M].add(p),o[P].add(p),o[V].add(p)}let T=this.groups;if(T.length===0)T=[{start:0,count:t.count}];for(let M=0,P=T.length;M<P;++M){let V=T[M],{start:N,count:W}=V;for(let rt=N,I=N+W;rt<I;rt+=3)m(t.getX(rt+0),t.getX(rt+1),t.getX(rt+2))}let w=new B,b=new B,C=new B,D=new B;function _(M){C.fromBufferAttribute(i,M),D.copy(C);let P=a[M];w.copy(P),w.sub(C.multiplyScalar(C.dot(P))).normalize(),b.crossVectors(D,P);let N=b.dot(o[M])<0?-1:1;r.setXYZW(M,w.x,w.y,w.z,N)}for(let M=0,P=n.count;M<P;++M)if(l[M])_(M);this._transformed=!0}computeVertexNormals(){let t=this.index,e=this.getAttribute("position");if(e!==void 0){let n=this.getAttribute("normal");if(n===void 0||n.count!==e.count)n=new Sn(new Float32Array(e.count*3),3),this.setAttribute("normal",n);else for(let d=0,h=n.count;d<h;d++)n.setXYZ(d,0,0,0);let i=new B,s=new B,r=new B,a=new B,o=new B,l=new B,c=new B,u=new B;if(t)for(let d=0,h=t.count;d<h;d+=3){let f=t.getX(d+0),g=t.getX(d+1),S=t.getX(d+2);i.fromBufferAttribute(e,f),s.fromBufferAttribute(e,g),r.fromBufferAttribute(e,S),c.subVectors(r,s),u.subVectors(i,s),c.cross(u),a.fromBufferAttribute(n,f),o.fromBufferAttribute(n,g),l.fromBufferAttribute(n,S),a.add(c),o.add(c),l.add(c),n.setXYZ(f,a.x,a.y,a.z),n.setXYZ(g,o.x,o.y,o.z),n.setXYZ(S,l.x,l.y,l.z)}else for(let d=0,h=e.count;d<h;d+=3)i.fromBufferAttribute(e,d+0),s.fromBufferAttribute(e,d+1),r.fromBufferAttribute(e,d+2),c.subVectors(r,s),u.subVectors(i,s),c.cross(u),n.setXYZ(d+0,c.x,c.y,c.z),n.setXYZ(d+1,c.x,c.y,c.z),n.setXYZ(d+2,c.x,c.y,c.z);this.normalizeNormals(),n.needsUpdate=!0}}normalizeNormals(){let t=this.attributes.normal;for(let e=0,n=t.count;e<n;e++)ln.fromBufferAttribute(t,e),ln.normalize(),t.setXYZ(e,ln.x,ln.y,ln.z)}toNonIndexed(){function t(a,o){let{array:l,itemSize:c,normalized:u}=a,d=new l.constructor(o.length*c),h=0,f=0;for(let g=0,S=o.length;g<S;g++){if(a.isInterleavedBufferAttribute)h=o[g]*a.data.stride+a.offset;else h=o[g]*c;for(let p=0;p<c;p++)d[f++]=l[h++]}return new Sn(d,c,u)}if(this.index===null)return te("BufferGeometry.toNonIndexed(): BufferGeometry is already non-indexed."),this;let e=new pn,n=this.index.array,i=this.attributes;for(let a in i){let o=i[a],l=t(o,n);e.setAttribute(a,l)}let s=this.morphAttributes;for(let a in s){let o=[],l=s[a];for(let c=0,u=l.length;c<u;c++){let d=l[c],h=t(d,n);o.push(h)}e.morphAttributes[a]=o}e.morphTargetsRelative=this.morphTargetsRelative;let r=this.groups;for(let a=0,o=r.length;a<o;a++){let l=r[a];e.addGroup(l.start,l.count,l.materialIndex)}return e}toJSON(){let t={metadata:{version:4.7,type:"BufferGeometry",generator:"BufferGeometry.toJSON"}};if(t.uuid=this.uuid,t.type=this.parameters!==void 0&&this._transformed===!0?"BufferGeometry":this.type,t.name=this.name,Object.keys(this.userData).length>0)t.userData=this.userData;if(this.parameters!==void 0&&this._transformed!==!0){let o=this.parameters;for(let l in o)if(o[l]!==void 0)t[l]=o[l];return t}t.data={attributes:{}};let e=this.index;if(e!==null)t.data.index={type:e.array.constructor.name,array:Array.prototype.slice.call(e.array)};let n=this.attributes;for(let o in n){let l=n[o];t.data.attributes[o]=l.toJSON(t.data)}let i={},s=!1;for(let o in this.morphAttributes){let l=this.morphAttributes[o],c=[];for(let u=0,d=l.length;u<d;u++){let h=l[u];c.push(h.toJSON(t.data))}if(c.length>0)i[o]=c,s=!0}if(s)t.data.morphAttributes=i,t.data.morphTargetsRelative=this.morphTargetsRelative;let r=this.groups;if(r.length>0)t.data.groups=JSON.parse(JSON.stringify(r));let a=this.boundingSphere;if(a!==null)t.data.boundingSphere=a.toJSON();return t}clone(){return new this.constructor().copy(this)}copy(t){this.index=null,this.attributes={},this.morphAttributes={},this.groups=[],this.boundingBox=null,this.boundingSphere=null;let e={};this.name=t.name;let n=t.index;if(n!==null)this.setIndex(n.clone());let i=t.attributes;for(let l in i){let c=i[l];this.setAttribute(l,c.clone(e))}let s=t.morphAttributes;for(let l in s){let c=[],u=s[l];for(let d=0,h=u.length;d<h;d++)c.push(u[d].clone(e));this.morphAttributes[l]=c}this.morphTargetsRelative=t.morphTargetsRelative;let r=t.groups;for(let l=0,c=r.length;l<c;l++){let u=r[l];this.addGroup(u.start,u.count,u.materialIndex)}let a=t.boundingBox;if(a!==null)this.boundingBox=a.clone();let o=t.boundingSphere;if(o!==null)this.boundingSphere=o.clone();return this.drawRange.start=t.drawRange.start,this.drawRange.count=t.drawRange.count,this.userData=t.userData,this._transformed=t._transformed,this}dispose(){this.dispatchEvent({type:"dispose"})}}var $o=new B,up=new B,dp=new oe;class fi{constructor(t=new B(1,0,0),e=0){this.isPlane=!0,this.normal=t,this.constant=e}set(t,e){return this.normal.copy(t),this.constant=e,this}setComponents(t,e,n,i){return this.normal.set(t,e,n),this.constant=i,this}setFromNormalAndCoplanarPoint(t,e){return this.normal.copy(t),this.constant=-e.dot(this.normal),this}setFromCoplanarPoints(t,e,n){let i=$o.subVectors(n,e).cross(up.subVectors(t,e)).normalize();return this.setFromNormalAndCoplanarPoint(i,t),this}copy(t){return this.normal.copy(t.normal),this.constant=t.constant,this}normalize(){let t=1/this.normal.length();return this.normal.multiplyScalar(t),this.constant*=t,this}negate(){return this.constant*=-1,this.normal.negate(),this}distanceToPoint(t){return this.normal.dot(t)+this.constant}distanceToSphere(t){return this.distanceToPoint(t.center)-t.radius}projectPoint(t,e){return e.copy(t).addScaledVector(this.normal,-this.distanceToPoint(t))}intersectLine(t,e,n=!0){let i=t.delta($o),s=this.normal.dot(i);if(s===0){if(this.distanceToPoint(t.start)===0)return e.copy(t.start);return null}let r=-(t.start.dot(this.normal)+this.constant)/s;if(n===!0&&(r<0||r>1))return null;return e.copy(t.start).addScaledVector(i,r)}intersectsLine(t){let e=this.distanceToPoint(t.start),n=this.distanceToPoint(t.end);return e<0&&n>0||n<0&&e>0}intersectsBox(t){return t.intersectsPlane(this)}intersectsSphere(t){return t.intersectsPlane(this)}coplanarPoint(t){return t.copy(this.normal).multiplyScalar(-this.constant)}applyMatrix4(t,e){let n=e||dp.getNormalMatrix(t),i=this.coplanarPoint($o).applyMatrix4(t),s=this.normal.applyMatrix3(n).normalize();return this.constant=-i.dot(s),this}translate(t){return this.constant-=t.dot(this.normal),this}equals(t){return t.normal.equals(this.normal)&&t.constant===this.constant}clone(){return new this.constructor().copy(this)}toJSON(){return{normal:this.normal.toArray(),constant:this.constant}}fromJSON(t){return this.normal.fromArray(t.normal),this.constant=t.constant,this}}var fp=0;class Pi extends Ci{constructor(){super(),this.isMaterial=!0,Object.defineProperty(this,"id",{value:fp++}),this.uuid=Ys(),this.name="",this.type="Material",this.blending=1,this.side=0,this.vertexColors=!1,this.opacity=1,this.transparent=!1,this.alphaHash=!1,this.blendSrc=204,this.blendDst=205,this.blendEquation=100,this.blendSrcAlpha=null,this.blendDstAlpha=null,this.blendEquationAlpha=null,this.blendColor=new ae(0,0,0),this.blendAlpha=0,this.depthFunc=3,this.depthTest=!0,this.depthWrite=!0,this.stencilWriteMask=255,this.stencilFunc=519,this.stencilRef=0,this.stencilFuncMask=255,this.stencilFail=7680,this.stencilZFail=7680,this.stencilZPass=7680,this.stencilWrite=!1,this.clippingPlanes=null,this.clipIntersection=!1,this.clipShadows=!1,this.shadowSide=null,this.colorWrite=!0,this.precision=null,this.polygonOffset=!1,this.polygonOffsetFactor=0,this.polygonOffsetUnits=0,this.dithering=!1,this.alphaToCoverage=!1,this.premultipliedAlpha=!1,this.forceSinglePass=!1,this.allowOverride=!0,this.visible=!0,this.toneMapped=!0,this.userData={},this.version=0,this._alphaTest=0}get alphaTest(){return this._alphaTest}set alphaTest(t){if(this._alphaTest>0!==t>0)this.version++;this._alphaTest=t}onBeforeRender(){}onBeforeCompile(){}customProgramCacheKey(){return this.onBeforeCompile.toString()}setValues(t){if(t===void 0)return;for(let e in t){let n=t[e];if(n===void 0){te(`Material: parameter '${e}' has value of undefined.`);continue}let i=this[e];if(i===void 0){te(`Material: '${e}' is not a property of THREE.${this.type}.`);continue}if(i&&i.isColor)i.set(n);else if(i&&i.isVector2&&(n&&n.isVector2)||i&&i.isEuler&&(n&&n.isEuler)||i&&i.isVector3&&(n&&n.isVector3))i.copy(n);else this[e]=n}}toJSON(t){let e=t===void 0||typeof t==="string";if(e)t={textures:{},images:{}};let n={metadata:{version:4.7,type:"Material",generator:"Material.toJSON"}};if(n.uuid=this.uuid,n.type=this.type,n.blending=this.blending,n.side=this.side,n.shadowSide=this.shadowSide,n.vertexColors=this.vertexColors,n.opacity=this.opacity,n.transparent=this.transparent,n.blendSrc=this.blendSrc,n.blendDst=this.blendDst,n.blendEquation=this.blendEquation,n.blendSrcAlpha=this.blendSrcAlpha,n.blendDstAlpha=this.blendDstAlpha,n.blendEquationAlpha=this.blendEquationAlpha,n.blendColor=this.blendColor.getHex(),n.blendAlpha=this.blendAlpha,n.depthFunc=this.depthFunc,n.depthTest=this.depthTest,n.depthWrite=this.depthWrite,n.colorWrite=this.colorWrite,n.clipIntersection=this.clipIntersection,n.clipShadows=this.clipShadows,n.stencilWriteMask=this.stencilWriteMask,n.stencilFunc=this.stencilFunc,n.stencilRef=this.stencilRef,n.stencilFuncMask=this.stencilFuncMask,n.stencilFail=this.stencilFail,n.stencilZFail=this.stencilZFail,n.stencilZPass=this.stencilZPass,n.stencilWrite=this.stencilWrite,n.polygonOffset=this.polygonOffset,n.polygonOffsetFactor=this.polygonOffsetFactor,n.polygonOffsetUnits=this.polygonOffsetUnits,n.dithering=this.dithering,n.alphaTest=this.alphaTest,n.alphaHash=this.alphaHash,n.alphaToCoverage=this.alphaToCoverage,n.premultipliedAlpha=this.premultipliedAlpha,n.forceSinglePass=this.forceSinglePass,n.allowOverride=this.allowOverride,n.visible=this.visible,n.toneMapped=this.toneMapped,n.name=this.name,this.color&&this.color.isColor)n.color=this.color.getHex();if(this.roughness!==void 0)n.roughness=this.roughness;if(this.metalness!==void 0)n.metalness=this.metalness;if(this.sheen!==void 0)n.sheen=this.sheen;if(this.sheenColor&&this.sheenColor.isColor)n.sheenColor=this.sheenColor.getHex();if(this.sheenRoughness!==void 0)n.sheenRoughness=this.sheenRoughness;if(this.emissive&&this.emissive.isColor)n.emissive=this.emissive.getHex();if(this.emissiveIntensity!==void 0)n.emissiveIntensity=this.emissiveIntensity;if(this.specular&&this.specular.isColor)n.specular=this.specular.getHex();if(this.specularIntensity!==void 0)n.specularIntensity=this.specularIntensity;if(this.specularColor&&this.specularColor.isColor)n.specularColor=this.specularColor.getHex();if(this.shininess!==void 0)n.shininess=this.shininess;if(this.clearcoat!==void 0)n.clearcoat=this.clearcoat;if(this.clearcoatRoughness!==void 0)n.clearcoatRoughness=this.clearcoatRoughness;if(this.diffuseRoughness!==void 0)n.diffuseRoughness=this.diffuseRoughness;if(this.diffuseRoughnessMap&&this.diffuseRoughnessMap.isTexture)n.diffuseRoughnessMap=this.diffuseRoughnessMap.toJSON(t).uuid;if(this.clearcoatMap&&this.clearcoatMap.isTexture)n.clearcoatMap=this.clearcoatMap.toJSON(t).uuid;if(this.clearcoatRoughnessMap&&this.clearcoatRoughnessMap.isTexture)n.clearcoatRoughnessMap=this.clearcoatRoughnessMap.toJSON(t).uuid;if(this.clearcoatNormalMap&&this.clearcoatNormalMap.isTexture)n.clearcoatNormalMap=this.clearcoatNormalMap.toJSON(t).uuid,n.clearcoatNormalScale=this.clearcoatNormalScale.toArray();if(this.sheenColorMap&&this.sheenColorMap.isTexture)n.sheenColorMap=this.sheenColorMap.toJSON(t).uuid;if(this.sheenRoughnessMap&&this.sheenRoughnessMap.isTexture)n.sheenRoughnessMap=this.sheenRoughnessMap.toJSON(t).uuid;if(this.dispersion!==void 0)n.dispersion=this.dispersion;if(this.retroreflectivity!==void 0)n.retroreflectivity=this.retroreflectivity;if(this.iridescence!==void 0)n.iridescence=this.iridescence;if(this.iridescenceIOR!==void 0)n.iridescenceIOR=this.iridescenceIOR;if(this.iridescenceThicknessMinimum!==void 0)n.iridescenceThicknessMinimum=this.iridescenceThicknessMinimum;if(this.iridescenceThicknessMaximum!==void 0)n.iridescenceThicknessMaximum=this.iridescenceThicknessMaximum;if(this.iridescenceMap&&this.iridescenceMap.isTexture)n.iridescenceMap=this.iridescenceMap.toJSON(t).uuid;if(this.iridescenceThicknessMap&&this.iridescenceThicknessMap.isTexture)n.iridescenceThicknessMap=this.iridescenceThicknessMap.toJSON(t).uuid;if(this.anisotropy!==void 0)n.anisotropy=this.anisotropy;if(this.anisotropyRotation!==void 0)n.anisotropyRotation=this.anisotropyRotation;if(this.anisotropyMap&&this.anisotropyMap.isTexture)n.anisotropyMap=this.anisotropyMap.toJSON(t).uuid;if(this.map&&this.map.isTexture)n.map=this.map.toJSON(t).uuid;if(this.matcap&&this.matcap.isTexture)n.matcap=this.matcap.toJSON(t).uuid;if(this.alphaMap&&this.alphaMap.isTexture)n.alphaMap=this.alphaMap.toJSON(t).uuid;if(this.lightMap&&this.lightMap.isTexture)n.lightMap=this.lightMap.toJSON(t).uuid,n.lightMapIntensity=this.lightMapIntensity;if(this.aoMap&&this.aoMap.isTexture)n.aoMap=this.aoMap.toJSON(t).uuid,n.aoMapIntensity=this.aoMapIntensity;if(this.bumpMap&&this.bumpMap.isTexture)n.bumpMap=this.bumpMap.toJSON(t).uuid,n.bumpScale=this.bumpScale;if(this.normalMap&&this.normalMap.isTexture)n.normalMap=this.normalMap.toJSON(t).uuid,n.normalMapType=this.normalMapType,n.normalScale=this.normalScale.toArray();if(this.displacementMap&&this.displacementMap.isTexture)n.displacementMap=this.displacementMap.toJSON(t).uuid,n.displacementScale=this.displacementScale,n.displacementBias=this.displacementBias;if(this.roughnessMap&&this.roughnessMap.isTexture)n.roughnessMap=this.roughnessMap.toJSON(t).uuid;if(this.metalnessMap&&this.metalnessMap.isTexture)n.metalnessMap=this.metalnessMap.toJSON(t).uuid;if(this.emissiveMap&&this.emissiveMap.isTexture)n.emissiveMap=this.emissiveMap.toJSON(t).uuid;if(this.specularMap&&this.specularMap.isTexture)n.specularMap=this.specularMap.toJSON(t).uuid;if(this.specularIntensityMap&&this.specularIntensityMap.isTexture)n.specularIntensityMap=this.specularIntensityMap.toJSON(t).uuid;if(this.specularColorMap&&this.specularColorMap.isTexture)n.specularColorMap=this.specularColorMap.toJSON(t).uuid;if(this.envMap&&this.envMap.isTexture){if(n.envMap=this.envMap.toJSON(t).uuid,this.combine!==void 0)n.combine=this.combine}if(this.envMapRotation!==void 0)n.envMapRotation=this.envMapRotation.toArray();if(this.envMapIntensity!==void 0)n.envMapIntensity=this.envMapIntensity;if(this.reflectivity!==void 0)n.reflectivity=this.reflectivity;if(this.refractionRatio!==void 0)n.refractionRatio=this.refractionRatio;if(this.gradientMap&&this.gradientMap.isTexture)n.gradientMap=this.gradientMap.toJSON(t).uuid;if(this.transmission!==void 0)n.transmission=this.transmission;if(this.transmissionMap&&this.transmissionMap.isTexture)n.transmissionMap=this.transmissionMap.toJSON(t).uuid;if(this.thickness!==void 0)n.thickness=this.thickness;if(this.thicknessMap&&this.thicknessMap.isTexture)n.thicknessMap=this.thicknessMap.toJSON(t).uuid;if(this.attenuationDistance!==void 0)n.attenuationDistance=this.attenuationDistance;if(this.attenuationColor!==void 0)n.attenuationColor=this.attenuationColor.getHex();if(this.size!==void 0)n.size=this.size;if(this.sizeAttenuation!==void 0)n.sizeAttenuation=this.sizeAttenuation;if(Array.isArray(this.clippingPlanes)&&this.clippingPlanes.length>0)n.clippingPlanes=this.clippingPlanes.map((s)=>s.toJSON());if(this.rotation!==void 0)n.rotation=this.rotation;if(this.depthPacking!==void 0)n.depthPacking=this.depthPacking;if(this.linewidth!==void 0)n.linewidth=this.linewidth;if(this.linecap!==void 0)n.linecap=this.linecap;if(this.linejoin!==void 0)n.linejoin=this.linejoin;if(this.dashSize!==void 0)n.dashSize=this.dashSize;if(this.gapSize!==void 0)n.gapSize=this.gapSize;if(this.scale!==void 0)n.scale=this.scale;if(this.wireframe!==void 0)n.wireframe=this.wireframe;if(this.wireframeLinewidth!==void 0)n.wireframeLinewidth=this.wireframeLinewidth;if(this.wireframeLinecap!==void 0)n.wireframeLinecap=this.wireframeLinecap;if(this.wireframeLinejoin!==void 0)n.wireframeLinejoin=this.wireframeLinejoin;if(this.flatShading!==void 0)n.flatShading=this.flatShading;if(this.fog!==void 0)n.fog=this.fog;if(Object.keys(this.userData).length>0)n.userData=this.userData;function i(s){let r=[];for(let a in s){let o=s[a];delete o.metadata,r.push(o)}return r}if(e){let s=i(t.textures),r=i(t.images);if(s.length>0)n.textures=s;if(r.length>0)n.images=r}return n}fromJSON(t,e){if(t.uuid!==void 0)this.uuid=t.uuid;if(t.name!==void 0)this.name=t.name;if(t.color!==void 0&&this.color!==void 0)this.color.setHex(t.color);if(t.roughness!==void 0)this.roughness=t.roughness;if(t.metalness!==void 0)this.metalness=t.metalness;if(t.sheen!==void 0)this.sheen=t.sheen;if(t.sheenColor!==void 0)this.sheenColor=new ae().setHex(t.sheenColor);if(t.sheenRoughness!==void 0)this.sheenRoughness=t.sheenRoughness;if(t.emissive!==void 0&&this.emissive!==void 0)this.emissive.setHex(t.emissive);if(t.specular!==void 0&&this.specular!==void 0)this.specular.setHex(t.specular);if(t.specularIntensity!==void 0)this.specularIntensity=t.specularIntensity;if(t.specularColor!==void 0&&this.specularColor!==void 0)this.specularColor.setHex(t.specularColor);if(t.shininess!==void 0)this.shininess=t.shininess;if(t.clearcoat!==void 0)this.clearcoat=t.clearcoat;if(t.clearcoatRoughness!==void 0)this.clearcoatRoughness=t.clearcoatRoughness;if(t.diffuseRoughness!==void 0)this.diffuseRoughness=t.diffuseRoughness;if(t.dispersion!==void 0)this.dispersion=t.dispersion;if(t.retroreflectivity!==void 0)this.retroreflectivity=t.retroreflectivity;if(t.iridescence!==void 0)this.iridescence=t.iridescence;if(t.iridescenceIOR!==void 0)this.iridescenceIOR=t.iridescenceIOR;if(t.iridescenceThicknessMinimum!==void 0)this.iridescenceThicknessMinimum=t.iridescenceThicknessMinimum;if(t.iridescenceThicknessMaximum!==void 0)this.iridescenceThicknessMaximum=t.iridescenceThicknessMaximum;if(t.iridescenceThicknessRange!==void 0)this.iridescenceThicknessMinimum=t.iridescenceThicknessRange[0],this.iridescenceThicknessMaximum=t.iridescenceThicknessRange[1];if(t.transmission!==void 0)this.transmission=t.transmission;if(t.thickness!==void 0)this.thickness=t.thickness;if(t.attenuationDistance!==void 0)this.attenuationDistance=t.attenuationDistance;if(t.attenuationColor!==void 0&&this.attenuationColor!==void 0)this.attenuationColor.setHex(t.attenuationColor);if(t.anisotropy!==void 0)this.anisotropy=t.anisotropy;if(t.anisotropyRotation!==void 0)this.anisotropyRotation=t.anisotropyRotation;if(t.fog!==void 0)this.fog=t.fog;if(t.flatShading!==void 0)this.flatShading=t.flatShading;if(t.blending!==void 0)this.blending=t.blending;if(t.combine!==void 0)this.combine=t.combine;if(t.side!==void 0)this.side=t.side;if(t.shadowSide!==void 0)this.shadowSide=t.shadowSide;if(t.opacity!==void 0)this.opacity=t.opacity;if(t.transparent!==void 0)this.transparent=t.transparent;if(t.alphaTest!==void 0)this.alphaTest=t.alphaTest;if(t.alphaHash!==void 0)this.alphaHash=t.alphaHash;if(t.depthFunc!==void 0)this.depthFunc=t.depthFunc;if(t.depthTest!==void 0)this.depthTest=t.depthTest;if(t.depthWrite!==void 0)this.depthWrite=t.depthWrite;if(t.colorWrite!==void 0)this.colorWrite=t.colorWrite;if(t.clippingPlanes!==void 0)this.clippingPlanes=t.clippingPlanes.map((n)=>new fi().fromJSON(n));if(t.clipIntersection!==void 0)this.clipIntersection=t.clipIntersection;if(t.clipShadows!==void 0)this.clipShadows=t.clipShadows;if(t.depthPacking!==void 0)this.depthPacking=t.depthPacking;if(t.blendSrc!==void 0)this.blendSrc=t.blendSrc;if(t.blendDst!==void 0)this.blendDst=t.blendDst;if(t.blendEquation!==void 0)this.blendEquation=t.blendEquation;if(t.blendSrcAlpha!==void 0)this.blendSrcAlpha=t.blendSrcAlpha;if(t.blendDstAlpha!==void 0)this.blendDstAlpha=t.blendDstAlpha;if(t.blendEquationAlpha!==void 0)this.blendEquationAlpha=t.blendEquationAlpha;if(t.blendColor!==void 0&&this.blendColor!==void 0)this.blendColor.setHex(t.blendColor);if(t.blendAlpha!==void 0)this.blendAlpha=t.blendAlpha;if(t.stencilWriteMask!==void 0)this.stencilWriteMask=t.stencilWriteMask;if(t.stencilFunc!==void 0)this.stencilFunc=t.stencilFunc;if(t.stencilRef!==void 0)this.stencilRef=t.stencilRef;if(t.stencilFuncMask!==void 0)this.stencilFuncMask=t.stencilFuncMask;if(t.stencilFail!==void 0)this.stencilFail=t.stencilFail;if(t.stencilZFail!==void 0)this.stencilZFail=t.stencilZFail;if(t.stencilZPass!==void 0)this.stencilZPass=t.stencilZPass;if(t.stencilWrite!==void 0)this.stencilWrite=t.stencilWrite;if(t.wireframe!==void 0)this.wireframe=t.wireframe;if(t.wireframeLinewidth!==void 0)this.wireframeLinewidth=t.wireframeLinewidth;if(t.wireframeLinecap!==void 0)this.wireframeLinecap=t.wireframeLinecap;if(t.wireframeLinejoin!==void 0)this.wireframeLinejoin=t.wireframeLinejoin;if(t.rotation!==void 0)this.rotation=t.rotation;if(t.linewidth!==void 0)this.linewidth=t.linewidth;if(t.linecap!==void 0)this.linecap=t.linecap;if(t.linejoin!==void 0)this.linejoin=t.linejoin;if(t.dashSize!==void 0)this.dashSize=t.dashSize;if(t.gapSize!==void 0)this.gapSize=t.gapSize;if(t.scale!==void 0)this.scale=t.scale;if(t.polygonOffset!==void 0)this.polygonOffset=t.polygonOffset;if(t.polygonOffsetFactor!==void 0)this.polygonOffsetFactor=t.polygonOffsetFactor;if(t.polygonOffsetUnits!==void 0)this.polygonOffsetUnits=t.polygonOffsetUnits;if(t.dithering!==void 0)this.dithering=t.dithering;if(t.alphaToCoverage!==void 0)this.alphaToCoverage=t.alphaToCoverage;if(t.premultipliedAlpha!==void 0)this.premultipliedAlpha=t.premultipliedAlpha;if(t.forceSinglePass!==void 0)this.forceSinglePass=t.forceSinglePass;if(t.allowOverride!==void 0)this.allowOverride=t.allowOverride;if(t.visible!==void 0)this.visible=t.visible;if(t.toneMapped!==void 0)this.toneMapped=t.toneMapped;if(t.userData!==void 0)this.userData=t.userData;if(t.vertexColors!==void 0)if(typeof t.vertexColors==="number")this.vertexColors=t.vertexColors>0;else this.vertexColors=t.vertexColors;if(t.size!==void 0)this.size=t.size;if(t.sizeAttenuation!==void 0)this.sizeAttenuation=t.sizeAttenuation;if(t.map!==void 0)this.map=e[t.map]||null;if(t.matcap!==void 0)this.matcap=e[t.matcap]||null;if(t.alphaMap!==void 0)this.alphaMap=e[t.alphaMap]||null;if(t.bumpMap!==void 0)this.bumpMap=e[t.bumpMap]||null;if(t.bumpScale!==void 0)this.bumpScale=t.bumpScale;if(t.normalMap!==void 0)this.normalMap=e[t.normalMap]||null;if(t.normalMapType!==void 0)this.normalMapType=t.normalMapType;if(t.normalScale!==void 0){let n=t.normalScale;if(Array.isArray(n)===!1)n=[n,n];this.normalScale=new bt().fromArray(n)}if(t.displacementMap!==void 0)this.displacementMap=e[t.displacementMap]||null;if(t.displacementScale!==void 0)this.displacementScale=t.displacementScale;if(t.displacementBias!==void 0)this.displacementBias=t.displacementBias;if(t.roughnessMap!==void 0)this.roughnessMap=e[t.roughnessMap]||null;if(t.metalnessMap!==void 0)this.metalnessMap=e[t.metalnessMap]||null;if(t.emissiveMap!==void 0)this.emissiveMap=e[t.emissiveMap]||null;if(t.emissiveIntensity!==void 0)this.emissiveIntensity=t.emissiveIntensity;if(t.specularMap!==void 0)this.specularMap=e[t.specularMap]||null;if(t.specularIntensityMap!==void 0)this.specularIntensityMap=e[t.specularIntensityMap]||null;if(t.specularColorMap!==void 0)this.specularColorMap=e[t.specularColorMap]||null;if(t.envMap!==void 0)this.envMap=e[t.envMap]||null;if(t.envMapRotation!==void 0)this.envMapRotation.fromArray(t.envMapRotation);if(t.envMapIntensity!==void 0)this.envMapIntensity=t.envMapIntensity;if(t.reflectivity!==void 0)this.reflectivity=t.reflectivity;if(t.refractionRatio!==void 0)this.refractionRatio=t.refractionRatio;if(t.lightMap!==void 0)this.lightMap=e[t.lightMap]||null;if(t.lightMapIntensity!==void 0)this.lightMapIntensity=t.lightMapIntensity;if(t.aoMap!==void 0)this.aoMap=e[t.aoMap]||null;if(t.aoMapIntensity!==void 0)this.aoMapIntensity=t.aoMapIntensity;if(t.gradientMap!==void 0)this.gradientMap=e[t.gradientMap]||null;if(t.clearcoatMap!==void 0)this.clearcoatMap=e[t.clearcoatMap]||null;if(t.clearcoatRoughnessMap!==void 0)this.clearcoatRoughnessMap=e[t.clearcoatRoughnessMap]||null;if(t.clearcoatNormalMap!==void 0)this.clearcoatNormalMap=e[t.clearcoatNormalMap]||null;if(t.clearcoatNormalScale!==void 0)this.clearcoatNormalScale=new bt().fromArray(t.clearcoatNormalScale);if(t.diffuseRoughnessMap!==void 0)this.diffuseRoughnessMap=e[t.diffuseRoughnessMap]||null;if(t.iridescenceMap!==void 0)this.iridescenceMap=e[t.iridescenceMap]||null;if(t.iridescenceThicknessMap!==void 0)this.iridescenceThicknessMap=e[t.iridescenceThicknessMap]||null;if(t.transmissionMap!==void 0)this.transmissionMap=e[t.transmissionMap]||null;if(t.thicknessMap!==void 0)this.thicknessMap=e[t.thicknessMap]||null;if(t.anisotropyMap!==void 0)this.anisotropyMap=e[t.anisotropyMap]||null;if(t.sheenColorMap!==void 0)this.sheenColorMap=e[t.sheenColorMap]||null;if(t.sheenRoughnessMap!==void 0)this.sheenRoughnessMap=e[t.sheenRoughnessMap]||null;return this}clone(){return new this.constructor().copy(this)}copy(t){this.name=t.name,this.blending=t.blending,this.side=t.side,this.vertexColors=t.vertexColors,this.opacity=t.opacity,this.transparent=t.transparent,this.blendSrc=t.blendSrc,this.blendDst=t.blendDst,this.blendEquation=t.blendEquation,this.blendSrcAlpha=t.blendSrcAlpha,this.blendDstAlpha=t.blendDstAlpha,this.blendEquationAlpha=t.blendEquationAlpha,this.blendColor.copy(t.blendColor),this.blendAlpha=t.blendAlpha,this.depthFunc=t.depthFunc,this.depthTest=t.depthTest,this.depthWrite=t.depthWrite,this.stencilWriteMask=t.stencilWriteMask,this.stencilFunc=t.stencilFunc,this.stencilRef=t.stencilRef,this.stencilFuncMask=t.stencilFuncMask,this.stencilFail=t.stencilFail,this.stencilZFail=t.stencilZFail,this.stencilZPass=t.stencilZPass,this.stencilWrite=t.stencilWrite;let e=t.clippingPlanes,n=null;if(e!==null){let i=e.length;n=Array(i);for(let s=0;s!==i;++s)n[s]=e[s].clone()}return this.clippingPlanes=n,this.clipIntersection=t.clipIntersection,this.clipShadows=t.clipShadows,this.shadowSide=t.shadowSide,this.colorWrite=t.colorWrite,this.precision=t.precision,this.polygonOffset=t.polygonOffset,this.polygonOffsetFactor=t.polygonOffsetFactor,this.polygonOffsetUnits=t.polygonOffsetUnits,this.dithering=t.dithering,this.alphaTest=t.alphaTest,this.alphaHash=t.alphaHash,this.alphaToCoverage=t.alphaToCoverage,this.premultipliedAlpha=t.premultipliedAlpha,this.forceSinglePass=t.forceSinglePass,this.allowOverride=t.allowOverride,this.visible=t.visible,this.toneMapped=t.toneMapped,this.userData=JSON.parse(JSON.stringify(t.userData)),this}dispose(){this.dispatchEvent({type:"dispose"})}set needsUpdate(t){if(t===!0)this.version++}}var Ti=new B,Ko=new B,oa=new B,la=new B;class Cr{constructor(t=new B,e=new B(0,0,-1)){this.origin=t,this.direction=e}set(t,e){return this.origin.copy(t),this.direction.copy(e),this}copy(t){return this.origin.copy(t.origin),this.direction.copy(t.direction),this}at(t,e){return e.copy(this.origin).addScaledVector(this.direction,t)}lookAt(t){return this.direction.copy(t).sub(this.origin).normalize(),this}recast(t){return this.origin.copy(this.at(t,Ti)),this}closestPointToPoint(t,e){e.subVectors(t,this.origin);let n=e.dot(this.direction);if(n<0)return e.copy(this.origin);return e.copy(this.origin).addScaledVector(this.direction,n)}distanceToPoint(t){return Math.sqrt(this.distanceSqToPoint(t))}distanceSqToPoint(t){let e=Ti.subVectors(t,this.origin).dot(this.direction);if(e<0)return this.origin.distanceToSquared(t);return Ti.copy(this.origin).addScaledVector(this.direction,e),Ti.distanceToSquared(t)}distanceSqToSegment(t,e,n,i){Ko.copy(t).add(e).multiplyScalar(.5),oa.copy(e).sub(t).normalize(),la.copy(this.origin).sub(Ko);let s=t.distanceTo(e)*.5,r=-this.direction.dot(oa),a=la.dot(this.direction),o=-la.dot(oa),l=la.lengthSq(),c=Math.abs(1-r*r),u,d,h,f;if(c>0)if(u=r*o-a,d=r*a-o,f=s*c,u>=0)if(d>=-f)if(d<=f){let g=1/c;u*=g,d*=g,h=u*(u+r*d+2*a)+d*(r*u+d+2*o)+l}else d=s,u=Math.max(0,-(r*d+a)),h=-u*u+d*(d+2*o)+l;else d=-s,u=Math.max(0,-(r*d+a)),h=-u*u+d*(d+2*o)+l;else if(d<=-f)u=Math.max(0,-(-r*s+a)),d=u>0?-s:Math.min(Math.max(-s,-o),s),h=-u*u+d*(d+2*o)+l;else if(d<=f)u=0,d=Math.min(Math.max(-s,-o),s),h=d*(d+2*o)+l;else u=Math.max(0,-(r*s+a)),d=u>0?s:Math.min(Math.max(-s,-o),s),h=-u*u+d*(d+2*o)+l;else d=r>0?-s:s,u=Math.max(0,-(r*d+a)),h=-u*u+d*(d+2*o)+l;if(n)n.copy(this.origin).addScaledVector(this.direction,u);if(i)i.copy(Ko).addScaledVector(oa,d);return h}intersectSphere(t,e){if(t.radius<0)return null;Ti.subVectors(t.center,this.origin);let n=Ti.dot(this.direction),i=Ti.dot(Ti)-n*n,s=t.radius*t.radius;if(i>s)return null;let r=Math.sqrt(s-i),a=n-r,o=n+r;if(o<0)return null;if(a<0)return this.at(o,e);return this.at(a,e)}intersectsSphere(t){if(t.radius<0)return!1;return this.distanceSqToPoint(t.center)<=t.radius*t.radius}distanceToPlane(t){let e=t.normal.dot(this.direction);if(e===0){if(t.distanceToPoint(this.origin)===0)return 0;return null}let n=-(this.origin.dot(t.normal)+t.constant)/e;return n>=0?n:null}intersectPlane(t,e){let n=this.distanceToPlane(t);if(n===null)return null;return this.at(n,e)}intersectsPlane(t){let e=t.distanceToPoint(this.origin);if(e===0)return!0;if(t.normal.dot(this.direction)*e<0)return!0;return!1}intersectBox(t,e){let n,i,s,r,a,o,l=1/this.direction.x,c=1/this.direction.y,u=1/this.direction.z,d=this.origin;if(l>=0)n=(t.min.x-d.x)*l,i=(t.max.x-d.x)*l;else n=(t.max.x-d.x)*l,i=(t.min.x-d.x)*l;if(c>=0)s=(t.min.y-d.y)*c,r=(t.max.y-d.y)*c;else s=(t.max.y-d.y)*c,r=(t.min.y-d.y)*c;if(n>r||s>i)return null;if(s>n||isNaN(n))n=s;if(r<i||isNaN(i))i=r;if(u>=0)a=(t.min.z-d.z)*u,o=(t.max.z-d.z)*u;else a=(t.max.z-d.z)*u,o=(t.min.z-d.z)*u;if(n>o||a>i)return null;if(a>n||n!==n)n=a;if(o<i||i!==i)i=o;if(i<0)return null;return this.at(n>=0?n:i,e)}intersectsBox(t){return this.intersectBox(t,Ti)!==null}intersectTriangle(t,e,n,i,s){let r=this.origin,a=this.direction,{x:o,y:l,z:c}=a,u=t.x-r.x,d=t.y-r.y,h=t.z-r.z,f=e.x-r.x,g=e.y-r.y,S=e.z-r.z,p=n.x-r.x,m=n.y-r.y,T=n.z-r.z,w=Math.abs(o),b=Math.abs(l),C=Math.abs(c),D,_,M,P,V,N,W,rt,I,Y,j,k;if(w>=b&&w>=C)if(M=o,N=u,I=f,k=p,o>=0)D=l,_=c,P=d,V=h,W=g,rt=S,Y=m,j=T;else D=c,_=l,P=h,V=d,W=S,rt=g,Y=T,j=m;else if(b>=C)if(M=l,N=d,I=g,k=m,l>=0)D=c,_=o,P=h,V=u,W=S,rt=f,Y=T,j=p;else D=o,_=c,P=u,V=h,W=f,rt=S,Y=p,j=T;else if(M=c,N=h,I=S,k=T,c>=0)D=o,_=l,P=u,V=d,W=f,rt=g,Y=p,j=m;else D=l,_=o,P=d,V=u,W=g,rt=f,Y=m,j=p;if(M===0)return null;let J=D/M,nt=_/M,ot=1/M,pt=P-J*N,Ft=V-nt*N,ct=W-J*I,mt=rt-nt*I,Bt=Y-J*k,$t=j-nt*k,Yt=Bt*mt-$t*ct,Ut=pt*$t-Ft*Bt,xe=ct*Ft-mt*pt;if(i){if(Yt<0||Ut<0||xe<0)return null}else if((Yt<0||Ut<0||xe<0)&&(Yt>0||Ut>0||xe>0))return null;let le=Yt+Ut+xe;if(le===0)return null;let Kt=ot*(Yt*N+Ut*I+xe*k);if(le>0?Kt<0:Kt>0)return null;return this.at(Kt/le,s)}applyMatrix4(t){return this.origin.applyMatrix4(t),this.direction.transformDirection(t),this}equals(t){return t.origin.equals(this.origin)&&t.direction.equals(this.direction)}clone(){return new this.constructor().copy(this)}}class Ir extends Pi{constructor(t){super(),this.isMeshBasicMaterial=!0,this.type="MeshBasicMaterial",this.color=new ae(16777215),this.map=null,this.lightMap=null,this.lightMapIntensity=1,this.aoMap=null,this.aoMapIntensity=1,this.specularMap=null,this.alphaMap=null,this.envMap=null,this.envMapRotation=new Un,this.combine=0,this.reflectivity=1,this.refractionRatio=.98,this.wireframe=!1,this.wireframeLinewidth=1,this.wireframeLinecap="round",this.wireframeLinejoin="round",this.fog=!0,this.setValues(t)}copy(t){return super.copy(t),this.color.copy(t.color),this.map=t.map,this.lightMap=t.lightMap,this.lightMapIntensity=t.lightMapIntensity,this.aoMap=t.aoMap,this.aoMapIntensity=t.aoMapIntensity,this.specularMap=t.specularMap,this.alphaMap=t.alphaMap,this.envMap=t.envMap,this.envMapRotation.copy(t.envMapRotation),this.combine=t.combine,this.reflectivity=t.reflectivity,this.refractionRatio=t.refractionRatio,this.wireframe=t.wireframe,this.wireframeLinewidth=t.wireframeLinewidth,this.wireframeLinecap=t.wireframeLinecap,this.wireframeLinejoin=t.wireframeLinejoin,this.fog=t.fog,this}}var Nh=new Re,ji=new Cr,ca=new Wi,Dh=new B,ha=new B,ua=new B,da=new B,Qo=new B,fa=new B,Uh=new B,pa=new B;class Ze extends cn{constructor(t=new pn,e=new Ir){super(),this.isMesh=!0,this.type="Mesh",this.geometry=t,this.material=e,this.morphTargetDictionary=void 0,this.morphTargetInfluences=void 0,this.count=1,this.updateMorphTargets()}copy(t,e){if(super.copy(t,e),t.morphTargetInfluences!==void 0)this.morphTargetInfluences=t.morphTargetInfluences.slice();else this.morphTargetInfluences=void 0;if(t.morphTargetDictionary!==void 0)this.morphTargetDictionary=Object.assign({},t.morphTargetDictionary);else this.morphTargetDictionary=void 0;return this.material=Array.isArray(t.material)?t.material.slice():t.material,this.geometry=t.geometry,this}updateMorphTargets(){let e=this.geometry.morphAttributes,n=Object.keys(e);if(n.length>0){let i=e[n[0]];if(i!==void 0){this.morphTargetInfluences=[],this.morphTargetDictionary={};for(let s=0,r=i.length;s<r;s++){let a=i[s].name||String(s);this.morphTargetInfluences.push(0),this.morphTargetDictionary[a]=s}}}}getVertexPosition(t,e){let n=this.geometry,i=n.attributes.position,s=n.morphAttributes.position,r=n.morphTargetsRelative;e.fromBufferAttribute(i,t);let a=this.morphTargetInfluences;if(s&&a){fa.set(0,0,0);for(let o=0,l=s.length;o<l;o++){let c=a[o],u=s[o];if(c===0)continue;if(Qo.fromBufferAttribute(u,t),r)fa.addScaledVector(Qo,c);else fa.addScaledVector(Qo.sub(e),c)}e.add(fa)}return e}intersectsFrustum(t){return t.intersectsObject(this)}raycast(t,e){let n=this.geometry,i=this.material,s=this.matrixWorld;if(i===void 0)return;if(n.boundingSphere===null)n.computeBoundingSphere();if(ca.copy(n.boundingSphere),ca.applyMatrix4(s),ji.copy(t.ray).recast(t.near),ca.containsPoint(ji.origin)===!1){if(ji.intersectSphere(ca,Dh)===null)return;if(ji.origin.distanceToSquared(Dh)>(t.far-t.near)**2)return}if(Nh.copy(s).invert(),ji.copy(t.ray).applyMatrix4(Nh),n.boundingBox!==null){if(ji.intersectsBox(n.boundingBox)===!1)return}this._computeIntersections(t,e,ji)}_computeIntersections(t,e,n){let i,s=this.geometry,r=this.material,a=s.index,o=s.attributes.position,l=s.attributes.uv,c=s.attributes.uv1,u=s.attributes.normal,{groups:d,drawRange:h}=s;if(a!==null)if(Array.isArray(r))for(let f=0,g=d.length;f<g;f++){let S=d[f],p=r[S.materialIndex],m=Math.max(S.start,h.start),T=Math.min(a.count,Math.min(S.start+S.count,h.start+h.count));for(let w=m,b=T;w<b;w+=3){let C=a.getX(w),D=a.getX(w+1),_=a.getX(w+2);if(i=ma(this,p,t,n,l,c,u,C,D,_),i)i.faceIndex=Math.floor(w/3),i.face.materialIndex=S.materialIndex,e.push(i)}}else{let f=Math.max(0,h.start),g=Math.min(a.count,h.start+h.count);for(let S=f,p=g;S<p;S+=3){let m=a.getX(S),T=a.getX(S+1),w=a.getX(S+2);if(i=ma(this,r,t,n,l,c,u,m,T,w),i)i.faceIndex=Math.floor(S/3),e.push(i)}}else if(o!==void 0)if(Array.isArray(r))for(let f=0,g=d.length;f<g;f++){let S=d[f],p=r[S.materialIndex],m=Math.max(S.start,h.start),T=Math.min(o.count,Math.min(S.start+S.count,h.start+h.count));for(let w=m,b=T;w<b;w+=3){let C=w,D=w+1,_=w+2;if(i=ma(this,p,t,n,l,c,u,C,D,_),i)i.faceIndex=Math.floor(w/3),i.face.materialIndex=S.materialIndex,e.push(i)}}else{let f=Math.max(0,h.start),g=Math.min(o.count,h.start+h.count);for(let S=f,p=g;S<p;S+=3){let m=S,T=S+1,w=S+2;if(i=ma(this,r,t,n,l,c,u,m,T,w),i)i.faceIndex=Math.floor(S/3),e.push(i)}}}}function pp(t,e,n,i,s,r,a,o){let l;if(e.side===1)l=i.intersectTriangle(a,r,s,!0,o);else l=i.intersectTriangle(s,r,a,e.side===0,o);if(l===null)return null;pa.copy(o),pa.applyMatrix4(t.matrixWorld);let c=n.ray.origin.distanceTo(pa);if(c<n.near||c>n.far)return null;return{distance:c,point:pa.clone(),object:t}}function ma(t,e,n,i,s,r,a,o,l,c){t.getVertexPosition(o,ha),t.getVertexPosition(l,ua),t.getVertexPosition(c,da);let u=pp(t,e,n,i,ha,ua,da,Uh);if(u){let d=new B;if(Vn.getBarycoord(Uh,ha,ua,da,d),s)u.uv=Vn.getInterpolatedAttribute(s,o,l,c,d,new bt);if(r)u.uv1=Vn.getInterpolatedAttribute(r,o,l,c,d,new bt);if(a){if(u.normal=Vn.getInterpolatedAttribute(a,o,l,c,d,new B),u.normal.dot(i.direction)>0)u.normal.multiplyScalar(-1)}let h={a:o,b:l,c,normal:new B,materialIndex:0};Vn.getNormal(ha,ua,da,h.normal),u.face=h,u.barycoord=d}return u}class cs extends fn{constructor(t=null,e=1,n=1,i,s,r,a,o,l=1003,c=1003,u,d){super(null,r,a,o,l,c,i,s,u,d),this.isDataTexture=!0,this.image={data:t,width:e,height:n},this.generateMipmaps=!1,this.flipY=!1,this.unpackAlignment=1}}class Wn extends Sn{constructor(t,e,n,i=1){super(t,e,n),this.isInstancedBufferAttribute=!0,this.meshPerAttribute=i}copy(t){return super.copy(t),this.meshPerAttribute=t.meshPerAttribute,this}toJSON(){let t=super.toJSON();return t.meshPerAttribute=this.meshPerAttribute,t.isInstancedBufferAttribute=!0,t}}var Ls=new Re,Fh=new Re,ga=[],Oh=new Ii,mp=new Re,hr=new Ze,ur=new Wi;class hs extends Ze{constructor(t,e,n){super(t,e),this.isInstancedMesh=!0,this.instanceMatrix=new Wn(new Float32Array(n*16),16),this.instanceColor=null,this.morphTexture=null,this.count=n,this.boundingBox=null,this.boundingSphere=null;for(let i=0;i<n;i++)this.setMatrixAt(i,mp)}computeBoundingBox(){let t=this.geometry,e=this.count;if(this.boundingBox===null)this.boundingBox=new Ii;if(t.boundingBox===null)t.computeBoundingBox();this.boundingBox.makeEmpty();for(let n=0;n<e;n++)this.getMatrixAt(n,Ls),Oh.copy(t.boundingBox).applyMatrix4(Ls),this.boundingBox.union(Oh)}computeBoundingSphere(){let t=this.geometry,e=this.count;if(this.boundingSphere===null)this.boundingSphere=new Wi;if(t.boundingSphere===null)t.computeBoundingSphere();this.boundingSphere.makeEmpty();for(let n=0;n<e;n++)this.getMatrixAt(n,Ls),ur.copy(t.boundingSphere).applyMatrix4(Ls),this.boundingSphere.union(ur)}copy(t,e){return super.copy(t,e),this.instanceMatrix.copy(t.instanceMatrix),this.morphTexture=t.morphTexture!==null?t.morphTexture.clone():null,this.instanceColor=t.instanceColor!==null?t.instanceColor.clone():null,this.count=t.count,this.boundingBox=t.boundingBox!==null?t.boundingBox.clone():null,this.boundingSphere=t.boundingSphere!==null?t.boundingSphere.clone():null,this}getColorAt(t,e){if(this.instanceColor===null)return e.setRGB(1,1,1);else return e.fromArray(this.instanceColor.array,t*3)}getMatrixAt(t,e){return e.fromArray(this.instanceMatrix.array,t*16)}getMorphAt(t,e){let n=e.morphTargetInfluences,i=this.morphTexture.source.data.data,s=n.length+1,r=t*s+1;for(let a=0;a<n.length;a++)n[a]=i[r+a]}raycast(t,e){let n=this.matrixWorld,i=this.count;if(hr.geometry=this.geometry,hr.material=this.material,hr.material===void 0)return;if(this.boundingSphere===null)this.computeBoundingSphere();if(ur.copy(this.boundingSphere),ur.applyMatrix4(n),t.ray.intersectsSphere(ur)===!1)return;for(let s=0;s<i;s++){this.getMatrixAt(s,Ls),Fh.multiplyMatrices(n,Ls),hr.matrixWorld=Fh,hr.raycast(t,ga);for(let r=0,a=ga.length;r<a;r++){let o=ga[r];o.instanceId=s,o.object=this,e.push(o)}ga.length=0}}setColorAt(t,e){if(this.instanceColor===null)this.instanceColor=new Wn(new Float32Array(this.instanceMatrix.count*3).fill(1),3);return e.toArray(this.instanceColor.array,t*3),this}setMatrixAt(t,e){return e.toArray(this.instanceMatrix.array,t*16),this}setMorphAt(t,e){let n=e.morphTargetInfluences,i=n.length+1;if(this.morphTexture===null)this.morphTexture=new cs(new Float32Array(i*this.count),i,this.count,1028,1015);let s=this.morphTexture.source.data.data,r=0;for(let l=0;l<n.length;l++)r+=n[l];let a=this.geometry.morphTargetsRelative?1:1-r,o=i*t;return s[o]=a,s.set(n,o+1),this}updateMorphTargets(){}dispose(){if(super.dispose(),this.instanceMatrix.dispose(),this.instanceColor!==null)this.instanceColor.dispose();if(this.morphTexture!==null)this.morphTexture.dispose(),this.morphTexture=null}}var ts=new Wi,gp=new bt(.5,.5),_a=new B;class ns{constructor(t=new fi,e=new fi,n=new fi,i=new fi,s=new fi,r=new fi){this.planes=[t,e,n,i,s,r]}set(t,e,n,i,s,r){let a=this.planes;return a[0].copy(t),a[1].copy(e),a[2].copy(n),a[3].copy(i),a[4].copy(s),a[5].copy(r),this}copy(t){let e=this.planes;for(let n=0;n<6;n++)e[n].copy(t.planes[n]);return this}setFromProjectionMatrix(t,e=2e3,n=!1){let i=this.planes,s=t.elements,r=s[0],a=s[1],o=s[2],l=s[3],c=s[4],u=s[5],d=s[6],h=s[7],f=s[8],g=s[9],S=s[10],p=s[11],m=s[12],T=s[13],w=s[14],b=s[15];if(i[0].setComponents(l-r,h-c,p-f,b-m).normalize(),i[1].setComponents(l+r,h+c,p+f,b+m).normalize(),i[2].setComponents(l+a,h+u,p+g,b+T).normalize(),i[3].setComponents(l-a,h-u,p-g,b-T).normalize(),n)i[4].setComponents(o,d,S,w).normalize(),i[5].setComponents(l-o,h-d,p-S,b-w).normalize();else if(i[4].setComponents(l-o,h-d,p-S,b-w).normalize(),e===2e3)i[5].setComponents(l+o,h+d,p+S,b+w).normalize();else if(e===2001)i[5].setComponents(o,d,S,w).normalize();else throw Error("THREE.Frustum.setFromProjectionMatrix(): Invalid coordinate system: "+e);return this}intersectsObject(t){if(t.boundingSphere!==void 0){if(t.boundingSphere===null)t.computeBoundingSphere();ts.copy(t.boundingSphere).applyMatrix4(t.matrixWorld)}else{let e=t.geometry;if(e.boundingSphere===null)e.computeBoundingSphere();ts.copy(e.boundingSphere).applyMatrix4(t.matrixWorld)}return this.intersectsSphere(ts)}intersectsSprite(t){ts.center.set(0,0,0);let e=gp.distanceTo(t.center);return ts.radius=.7071067811865476+e,ts.applyMatrix4(t.matrixWorld),this.intersectsSphere(ts)}intersectsSphere(t){let e=this.planes,n=t.center,i=-t.radius;for(let s=0;s<6;s++)if(e[s].distanceToPoint(n)<i)return!1;return!0}intersectsBox(t){let e=this.planes;for(let n=0;n<6;n++){let i=e[n];if(_a.x=i.normal.x>0?t.max.x:t.min.x,_a.y=i.normal.y>0?t.max.y:t.min.y,_a.z=i.normal.z>0?t.max.z:t.min.z,i.distanceToPoint(_a)<0)return!1}return!0}containsPoint(t){let e=this.planes;for(let n=0;n<6;n++)if(e[n].distanceToPoint(t)<0)return!1;return!0}clone(){return new this.constructor().copy(this)}}var Bh=new Re;class Wa{constructor(){this.coordinateSystem=2e3,this._frustums=[],this._count=0}setFromArrayCamera(t){let e=t.cameras,n=this._frustums;for(let i=0;i<e.length;i++){let s=e[i];if(Bh.multiplyMatrices(s.projectionMatrix,s.matrixWorldInverse),n[i]===void 0)n[i]=new ns;n[i].setFromProjectionMatrix(Bh,s.coordinateSystem,s.reversedDepth)}return this._count=e.length,this}getFrustum(t){return this._frustums[t]}intersectsObject(t){let e=this._frustums;for(let n=0;n<this._count;n++)if(e[n].intersectsObject(t))return!0;return!1}intersectsSprite(t){let e=this._frustums;for(let n=0;n<this._count;n++)if(e[n].intersectsSprite(t))return!0;return!1}intersectsSphere(t){let e=this._frustums;for(let n=0;n<this._count;n++)if(e[n].intersectsSphere(t))return!0;return!1}intersectsBox(t){let e=this._frustums;for(let n=0;n<this._count;n++)if(e[n].intersectsBox(t))return!0;return!1}containsPoint(t){let e=this._frustums;for(let n=0;n<this._count;n++)if(e[n].containsPoint(t))return!0;return!1}copy(t){this.coordinateSystem=t.coordinateSystem;let e=this._frustums,n=t._frustums;for(let i=0;i<t._count;i++){if(e[i]===void 0)e[i]=new ns;e[i].copy(n[i])}return this._count=t._count,this}clone(){return new Wa().copy(this)}}class Pr extends Pi{constructor(t){super(),this.isPointsMaterial=!0,this.type="PointsMaterial",this.color=new ae(16777215),this.map=null,this.alphaMap=null,this.size=1,this.sizeAttenuation=!0,this.fog=!0,this.setValues(t)}copy(t){return super.copy(t),this.color.copy(t.color),this.map=t.map,this.alphaMap=t.alphaMap,this.size=t.size,this.sizeAttenuation=t.sizeAttenuation,this.fog=t.fog,this}}var zh=new Re,il=new Cr,xa=new Wi,va=new B;class Xa extends cn{constructor(t=new pn,e=new Pr){super(),this.isPoints=!0,this.type="Points",this.geometry=t,this.material=e,this.morphTargetDictionary=void 0,this.morphTargetInfluences=void 0,this.updateMorphTargets()}copy(t,e){if(super.copy(t,e),t.morphTargetInfluences!==void 0)this.morphTargetInfluences=t.morphTargetInfluences.slice();else this.morphTargetInfluences=void 0;if(t.morphTargetDictionary!==void 0)this.morphTargetDictionary=Object.assign({},t.morphTargetDictionary);else this.morphTargetDictionary=void 0;return this.material=Array.isArray(t.material)?t.material.slice():t.material,this.geometry=t.geometry,this}intersectsFrustum(t){return t.intersectsObject(this)}raycast(t,e){let n=this.geometry,i=this.matrixWorld,s=t.params.Points.threshold,r=n.drawRange;if(n.boundingSphere===null)n.computeBoundingSphere();if(xa.copy(n.boundingSphere),xa.applyMatrix4(i),xa.radius+=s,t.ray.intersectsSphere(xa)===!1)return;zh.copy(i).invert(),il.copy(t.ray).applyMatrix4(zh);let a=s/((this.scale.x+this.scale.y+this.scale.z)/3),o=a*a,l=n.index,u=n.attributes.position;if(l!==null){let d=Math.max(0,r.start),h=Math.min(l.count,r.start+r.count);for(let f=d,g=h;f<g;f++){let S=l.getX(f);va.fromBufferAttribute(u,S),kh(va,S,o,i,t,e,this)}}else{let d=Math.max(0,r.start),h=Math.min(u.count,r.start+r.count);for(let f=d,g=h;f<g;f++)va.fromBufferAttribute(u,f),kh(va,f,o,i,t,e,this)}}updateMorphTargets(){let e=this.geometry.morphAttributes,n=Object.keys(e);if(n.length>0){let i=e[n[0]];if(i!==void 0){this.morphTargetInfluences=[],this.morphTargetDictionary={};for(let s=0,r=i.length;s<r;s++){let a=i[s].name||String(s);this.morphTargetInfluences.push(0),this.morphTargetDictionary[a]=s}}}}}function kh(t,e,n,i,s,r,a){let o=il.distanceSqToPoint(t);if(o<n){let l=new B;il.closestPointToPoint(t,l),l.applyMatrix4(i);let c=s.ray.origin.distanceTo(l);if(c<s.near||c>s.far)return;r.push({distance:c,distanceToRay:Math.sqrt(o),point:l,index:e,face:null,faceIndex:null,barycoord:null,object:a})}}class qa extends fn{constructor(t=[],e=301,n,i,s,r,a,o,l,c){super(t,e,n,i,s,r,a,o,l,c),this.isCubeTexture=!0,this.flipY=!1}get images(){return this.image}set images(t){this.image=t}}class Zs extends fn{constructor(t,e,n,i,s,r,a,o,l){super(t,e,n,i,s,r,a,o,l),this.isCanvasTexture=!0,this.needsUpdate=!0}}class Xi extends fn{constructor(t,e,n=1014,i,s,r,a=1003,o=1003,l,c=1026,u=1){if(c!==1026&&c!==1027)throw Error("THREE.DepthTexture: format must be either THREE.DepthFormat or THREE.DepthStencilFormat");let d={width:t,height:e,depth:u};super(d,i,s,r,a,o,c,n,l),this.isDepthTexture=!0,this.flipY=!1,this.generateMipmaps=!1,this.compareFunction=null}copy(t){return super.copy(t),this.source=new Tr(Object.assign({},t.image)),this.compareFunction=t.compareFunction,this}toJSON(t){let e=super.toJSON(t);return e.compareFunction=this.compareFunction,e}}class Ya extends Xi{constructor(t,e=1014,n=301,i,s,r=1003,a=1003,o,l=1026){let c={width:t,height:t,depth:1},u=[c,c,c,c,c,c];super(t,t,e,n,i,s,r,a,o,l),this.image=u,this.isCubeDepthTexture=!0,this.isCubeTexture=!0}get images(){return this.image}set images(t){this.image=t}}class Za extends fn{constructor(t=null){super(),this.sourceTexture=t,this.isExternalTexture=!0}copy(t){return super.copy(t),this.sourceTexture=t.sourceTexture,this}}class qi extends pn{constructor(t=1,e=1,n=1,i=1,s=1,r=1){super(),this.type="BoxGeometry",this.parameters={width:t,height:e,depth:n,widthSegments:i,heightSegments:s,depthSegments:r};let a=this;i=Math.floor(i),s=Math.floor(s),r=Math.floor(r);let o=[],l=[],c=[],u=[],d=0,h=0;f("z","y","x",-1,-1,n,e,t,r,s,0),f("z","y","x",1,-1,n,e,-t,r,s,1),f("x","z","y",1,1,t,n,e,i,r,2),f("x","z","y",1,-1,t,n,-e,i,r,3),f("x","y","z",1,-1,t,e,n,i,s,4),f("x","y","z",-1,-1,t,e,-n,i,s,5),this.setIndex(o),this.setAttribute("position",new en(l,3)),this.setAttribute("normal",new en(c,3)),this.setAttribute("uv",new en(u,2));function f(g,S,p,m,T,w,b,C,D,_,M){let P=w/D,V=b/_,N=w/2,W=b/2,rt=C/2,I=D+1,Y=_+1,j=0,k=0,J=new B;for(let nt=0;nt<Y;nt++){let ot=nt*V-W;for(let pt=0;pt<I;pt++){let Ft=pt*P-N;J[g]=Ft*m,J[S]=ot*T,J[p]=rt,l.push(J.x,J.y,J.z),J[g]=0,J[S]=0,J[p]=C>0?1:-1,c.push(J.x,J.y,J.z),u.push(pt/D),u.push(1-nt/_),j+=1}}for(let nt=0;nt<_;nt++)for(let ot=0;ot<D;ot++){let pt=d+ot+I*nt,Ft=d+ot+I*(nt+1),ct=d+(ot+1)+I*(nt+1),mt=d+(ot+1)+I*nt;o.push(pt,Ft,mt),o.push(Ft,ct,mt),k+=6}a.addGroup(h,k,M),h+=k,d+=j}}copy(t){return super.copy(t),this.parameters=Object.assign({},t.parameters),this}static fromJSON(t){return new qi(t.width,t.height,t.depth,t.widthSegments,t.heightSegments,t.depthSegments)}}class Yn{constructor(){this.type="Curve",this.arcLengthDivisions=200,this.needsUpdate=!1,this.cacheArcLengths=null}getPoint(){te("Curve: .getPoint() not implemented.")}getPointAt(t,e){let n=this.getUtoTmapping(t);return this.getPoint(n,e)}getPoints(t=5){let e=[];for(let n=0;n<=t;n++)e.push(this.getPoint(n/t));return e}getSpacedPoints(t=5){let e=[];for(let n=0;n<=t;n++)e.push(this.getPointAt(n/t));return e}getLength(){let t=this.getLengths();return t[t.length-1]}getLengths(t=this.arcLengthDivisions){if(this.cacheArcLengths&&this.cacheArcLengths.length===t+1&&!this.needsUpdate)return this.cacheArcLengths;this.needsUpdate=!1;let e=[],n,i=this.getPoint(0),s=0;e.push(0);for(let r=1;r<=t;r++)n=this.getPoint(r/t),s+=n.distanceTo(i),e.push(s),i=n;return this.cacheArcLengths=e,e}updateArcLengths(){this.needsUpdate=!0,this.getLengths()}getUtoTmapping(t,e=null){let n=this.getLengths(),i=0,s=n.length,r;if(e)r=e;else r=t*n[s-1];let a=0,o=s-1,l;while(a<=o)if(i=Math.floor(a+(o-a)/2),l=n[i]-r,l<0)a=i+1;else if(l>0)o=i-1;else{o=i;break}if(i=o,n[i]===r)return i/(s-1);let c=n[i],d=n[i+1]-c,h=(r-c)/d;return(i+h)/(s-1)}getTangent(t,e){let i=t-1e-4,s=t+1e-4;if(i<0)i=0;if(s>1)s=1;let r=this.getPoint(i),a=this.getPoint(s),o=e||(r.isVector2?new bt:new B);return o.copy(a).sub(r).normalize(),o}getTangentAt(t,e){let n=this.getUtoTmapping(t);return this.getTangent(n,e)}computeFrenetFrames(t,e=!1){let n=new B,i=[],s=[],r=[],a=new B,o=new Re;for(let h=0;h<=t;h++){let f=h/t;i[h]=this.getTangentAt(f,new B)}s[0]=new B,r[0]=new B;let l=Number.MAX_VALUE,c=Math.abs(i[0].x),u=Math.abs(i[0].y),d=Math.abs(i[0].z);if(c<=l)l=c,n.set(1,0,0);if(u<=l)l=u,n.set(0,1,0);if(d<=l)n.set(0,0,1);a.crossVectors(i[0],n).normalize(),s[0].crossVectors(i[0],a),r[0].crossVectors(i[0],s[0]);for(let h=1;h<=t;h++){if(s[h]=s[h-1].clone(),r[h]=r[h-1].clone(),a.crossVectors(i[h-1],i[h]),a.length()>Number.EPSILON){a.normalize();let f=Math.acos(_e(i[h-1].dot(i[h]),-1,1));s[h].applyMatrix4(o.makeRotationAxis(a,f))}r[h].crossVectors(i[h],s[h])}if(e===!0){let h=Math.acos(_e(s[0].dot(s[t]),-1,1));if(h/=t,i[0].dot(a.crossVectors(s[0],s[t]))>0)h=-h;for(let f=1;f<=t;f++)s[f].applyMatrix4(o.makeRotationAxis(i[f],h*f)),r[f].crossVectors(i[f],s[f])}return{tangents:i,normals:s,binormals:r}}clone(){return new this.constructor().copy(this)}copy(t){return this.arcLengthDivisions=t.arcLengthDivisions,this.cacheArcLengths=null,this}toJSON(){let t={metadata:{version:4.7,type:"Curve",generator:"Curve.toJSON"}};return t.arcLengthDivisions=this.arcLengthDivisions,t.type=this.type,t}fromJSON(t){return this.arcLengthDivisions=t.arcLengthDivisions,this.cacheArcLengths=null,this}}class Lr extends Yn{constructor(t=0,e=0,n=1,i=1,s=0,r=Math.PI*2,a=!1,o=0){super(),this.isEllipseCurve=!0,this.type="EllipseCurve",this.aX=t,this.aY=e,this.xRadius=n,this.yRadius=i,this.aStartAngle=s,this.aEndAngle=r,this.aClockwise=a,this.aRotation=o}getPoint(t,e=new bt){let n=e,i=Math.PI*2,s=this.aEndAngle-this.aStartAngle,r=Math.abs(s)<Number.EPSILON;while(s<0)s+=i;while(s>i)s-=i;if(s<Number.EPSILON)if(r)s=0;else s=i;if(this.aClockwise===!0&&!r)if(s===i)s=-i;else s=s-i;let a=this.aStartAngle+t*s,o=this.aX+this.xRadius*Math.cos(a),l=this.aY+this.yRadius*Math.sin(a);if(this.aRotation!==0){let c=Math.cos(this.aRotation),u=Math.sin(this.aRotation),d=o-this.aX,h=l-this.aY;o=d*c-h*u+this.aX,l=d*u+h*c+this.aY}return n.set(o,l)}copy(t){return super.copy(t),this.aX=t.aX,this.aY=t.aY,this.xRadius=t.xRadius,this.yRadius=t.yRadius,this.aStartAngle=t.aStartAngle,this.aEndAngle=t.aEndAngle,this.aClockwise=t.aClockwise,this.aRotation=t.aRotation,this}toJSON(){let t=super.toJSON();return t.aX=this.aX,t.aY=this.aY,t.xRadius=this.xRadius,t.yRadius=this.yRadius,t.aStartAngle=this.aStartAngle,t.aEndAngle=this.aEndAngle,t.aClockwise=this.aClockwise,t.aRotation=this.aRotation,t}fromJSON(t){return super.fromJSON(t),this.aX=t.aX,this.aY=t.aY,this.xRadius=t.xRadius,this.yRadius=t.yRadius,this.aStartAngle=t.aStartAngle,this.aEndAngle=t.aEndAngle,this.aClockwise=t.aClockwise,this.aRotation=t.aRotation,this}}class fc extends Lr{constructor(t,e,n,i,s,r){super(t,e,n,n,i,s,r),this.isArcCurve=!0,this.type="ArcCurve"}}function pc(){let t=0,e=0,n=0,i=0;function s(r,a,o,l){t=r,e=o,n=-3*r+3*a-2*o-l,i=2*r-2*a+o+l}return{initCatmullRom:function(r,a,o,l,c){s(a,o,c*(o-r),c*(l-a))},initNonuniformCatmullRom:function(r,a,o,l,c,u,d){let h=(a-r)/c-(o-r)/(c+u)+(o-a)/u,f=(o-a)/u-(l-a)/(u+d)+(l-o)/d;h*=u,f*=u,s(a,o,h,f)},calc:function(r){let a=r*r,o=a*r;return t+e*r+n*a+i*o}}}var Gh=new B,Hh=new B,jo=new pc,tl=new pc,el=new pc;class mc extends Yn{constructor(t=[],e=!1,n="centripetal",i=.5){super(),this.isCatmullRomCurve3=!0,this.type="CatmullRomCurve3",this.points=t,this.closed=e,this.curveType=n,this.tension=i}getPoint(t,e=new B){let n=e,i=this.points,s=i.length,r=(s-(this.closed?0:1))*t,a=Math.floor(r),o=r-a;if(this.closed)a+=a>0?0:(Math.floor(Math.abs(a)/s)+1)*s;else if(o===0&&a===s-1)a=s-2,o=1;let l,c;if(this.closed||a>0)l=i[(a-1)%s];else Hh.subVectors(i[0],i[1]).add(i[0]),l=Hh;let u=i[a%s],d=i[(a+1)%s];if(this.closed||a+2<s)c=i[(a+2)%s];else Gh.subVectors(i[s-1],i[s-2]).add(i[s-1]),c=Gh;if(this.curveType==="centripetal"||this.curveType==="chordal"){let h=this.curveType==="chordal"?.5:.25,f=Math.pow(l.distanceToSquared(u),h),g=Math.pow(u.distanceToSquared(d),h),S=Math.pow(d.distanceToSquared(c),h);if(g<1e-4)g=1;if(f<1e-4)f=g;if(S<1e-4)S=g;jo.initNonuniformCatmullRom(l.x,u.x,d.x,c.x,f,g,S),tl.initNonuniformCatmullRom(l.y,u.y,d.y,c.y,f,g,S),el.initNonuniformCatmullRom(l.z,u.z,d.z,c.z,f,g,S)}else if(this.curveType==="catmullrom")jo.initCatmullRom(l.x,u.x,d.x,c.x,this.tension),tl.initCatmullRom(l.y,u.y,d.y,c.y,this.tension),el.initCatmullRom(l.z,u.z,d.z,c.z,this.tension);return n.set(jo.calc(o),tl.calc(o),el.calc(o)),n}copy(t){super.copy(t),this.points=[];for(let e=0,n=t.points.length;e<n;e++){let i=t.points[e];this.points.push(i.clone())}return this.closed=t.closed,this.curveType=t.curveType,this.tension=t.tension,this}toJSON(){let t=super.toJSON();t.points=[];for(let e=0,n=this.points.length;e<n;e++){let i=this.points[e];t.points.push(i.toArray())}return t.closed=this.closed,t.curveType=this.curveType,t.tension=this.tension,t}fromJSON(t){super.fromJSON(t),this.points=[];for(let e=0,n=t.points.length;e<n;e++){let i=t.points[e];this.points.push(new B().fromArray(i))}return this.closed=t.closed,this.curveType=t.curveType,this.tension=t.tension,this}}function Vh(t,e,n,i,s){let r=(i-e)*.5,a=(s-n)*.5,o=t*t,l=t*o;return(2*n-2*i+r+a)*l+(-3*n+3*i-2*r-a)*o+r*t+n}function _p(t,e){let n=1-t;return n*n*e}function xp(t,e){return 2*(1-t)*t*e}function vp(t,e){return t*t*e}function fr(t,e,n,i){return _p(t,e)+xp(t,n)+vp(t,i)}function yp(t,e){let n=1-t;return n*n*n*e}function Mp(t,e){let n=1-t;return 3*n*n*t*e}function Sp(t,e){return 3*(1-t)*t*t*e}function bp(t,e){return t*t*t*e}function pr(t,e,n,i,s){return yp(t,e)+Mp(t,n)+Sp(t,i)+bp(t,s)}class Ja extends Yn{constructor(t=new bt,e=new bt,n=new bt,i=new bt){super(),this.isCubicBezierCurve=!0,this.type="CubicBezierCurve",this.v0=t,this.v1=e,this.v2=n,this.v3=i}getPoint(t,e=new bt){let n=e,i=this.v0,s=this.v1,r=this.v2,a=this.v3;return n.set(pr(t,i.x,s.x,r.x,a.x),pr(t,i.y,s.y,r.y,a.y)),n}copy(t){return super.copy(t),this.v0.copy(t.v0),this.v1.copy(t.v1),this.v2.copy(t.v2),this.v3.copy(t.v3),this}toJSON(){let t=super.toJSON();return t.v0=this.v0.toArray(),t.v1=this.v1.toArray(),t.v2=this.v2.toArray(),t.v3=this.v3.toArray(),t}fromJSON(t){return super.fromJSON(t),this.v0.fromArray(t.v0),this.v1.fromArray(t.v1),this.v2.fromArray(t.v2),this.v3.fromArray(t.v3),this}}class gc extends Yn{constructor(t=new B,e=new B,n=new B,i=new B){super(),this.isCubicBezierCurve3=!0,this.type="CubicBezierCurve3",this.v0=t,this.v1=e,this.v2=n,this.v3=i}getPoint(t,e=new B){let n=e,i=this.v0,s=this.v1,r=this.v2,a=this.v3;return n.set(pr(t,i.x,s.x,r.x,a.x),pr(t,i.y,s.y,r.y,a.y),pr(t,i.z,s.z,r.z,a.z)),n}copy(t){return super.copy(t),this.v0.copy(t.v0),this.v1.copy(t.v1),this.v2.copy(t.v2),this.v3.copy(t.v3),this}toJSON(){let t=super.toJSON();return t.v0=this.v0.toArray(),t.v1=this.v1.toArray(),t.v2=this.v2.toArray(),t.v3=this.v3.toArray(),t}fromJSON(t){return super.fromJSON(t),this.v0.fromArray(t.v0),this.v1.fromArray(t.v1),this.v2.fromArray(t.v2),this.v3.fromArray(t.v3),this}}class $a extends Yn{constructor(t=new bt,e=new bt){super(),this.isLineCurve=!0,this.type="LineCurve",this.v1=t,this.v2=e}getPoint(t,e=new bt){let n=e;if(t===1)n.copy(this.v2);else n.copy(this.v2).sub(this.v1),n.multiplyScalar(t).add(this.v1);return n}getPointAt(t,e){return this.getPoint(t,e)}getTangent(t,e=new bt){return e.subVectors(this.v2,this.v1).normalize()}getTangentAt(t,e){return this.getTangent(t,e)}copy(t){return super.copy(t),this.v1.copy(t.v1),this.v2.copy(t.v2),this}toJSON(){let t=super.toJSON();return t.v1=this.v1.toArray(),t.v2=this.v2.toArray(),t}fromJSON(t){return super.fromJSON(t),this.v1.fromArray(t.v1),this.v2.fromArray(t.v2),this}}class _c extends Yn{constructor(t=new B,e=new B){super(),this.isLineCurve3=!0,this.type="LineCurve3",this.v1=t,this.v2=e}getPoint(t,e=new B){let n=e;if(t===1)n.copy(this.v2);else n.copy(this.v2).sub(this.v1),n.multiplyScalar(t).add(this.v1);return n}getPointAt(t,e){return this.getPoint(t,e)}getTangent(t,e=new B){return e.subVectors(this.v2,this.v1).normalize()}getTangentAt(t,e){return this.getTangent(t,e)}copy(t){return super.copy(t),this.v1.copy(t.v1),this.v2.copy(t.v2),this}toJSON(){let t=super.toJSON();return t.v1=this.v1.toArray(),t.v2=this.v2.toArray(),t}fromJSON(t){return super.fromJSON(t),this.v1.fromArray(t.v1),this.v2.fromArray(t.v2),this}}class Ka extends Yn{constructor(t=new bt,e=new bt,n=new bt){super(),this.isQuadraticBezierCurve=!0,this.type="QuadraticBezierCurve",this.v0=t,this.v1=e,this.v2=n}getPoint(t,e=new bt){let n=e,i=this.v0,s=this.v1,r=this.v2;return n.set(fr(t,i.x,s.x,r.x),fr(t,i.y,s.y,r.y)),n}copy(t){return super.copy(t),this.v0.copy(t.v0),this.v1.copy(t.v1),this.v2.copy(t.v2),this}toJSON(){let t=super.toJSON();return t.v0=this.v0.toArray(),t.v1=this.v1.toArray(),t.v2=this.v2.toArray(),t}fromJSON(t){return super.fromJSON(t),this.v0.fromArray(t.v0),this.v1.fromArray(t.v1),this.v2.fromArray(t.v2),this}}class xc extends Yn{constructor(t=new B,e=new B,n=new B){super(),this.isQuadraticBezierCurve3=!0,this.type="QuadraticBezierCurve3",this.v0=t,this.v1=e,this.v2=n}getPoint(t,e=new B){let n=e,i=this.v0,s=this.v1,r=this.v2;return n.set(fr(t,i.x,s.x,r.x),fr(t,i.y,s.y,r.y),fr(t,i.z,s.z,r.z)),n}copy(t){return super.copy(t),this.v0.copy(t.v0),this.v1.copy(t.v1),this.v2.copy(t.v2),this}toJSON(){let t=super.toJSON();return t.v0=this.v0.toArray(),t.v1=this.v1.toArray(),t.v2=this.v2.toArray(),t}fromJSON(t){return super.fromJSON(t),this.v0.fromArray(t.v0),this.v1.fromArray(t.v1),this.v2.fromArray(t.v2),this}}class Qa extends Yn{constructor(t=[]){super(),this.isSplineCurve=!0,this.type="SplineCurve",this.points=t}getPoint(t,e=new bt){let n=e,i=this.points,s=(i.length-1)*t,r=Math.floor(s),a=s-r,o=i[r===0?r:r-1],l=i[r],c=i[r>i.length-2?i.length-1:r+1],u=i[r>i.length-3?i.length-1:r+2];return n.set(Vh(a,o.x,l.x,c.x,u.x),Vh(a,o.y,l.y,c.y,u.y)),n}copy(t){super.copy(t),this.points=[];for(let e=0,n=t.points.length;e<n;e++){let i=t.points[e];this.points.push(i.clone())}return this}toJSON(){let t=super.toJSON();t.points=[];for(let e=0,n=this.points.length;e<n;e++){let i=this.points[e];t.points.push(i.toArray())}return t}fromJSON(t){super.fromJSON(t),this.points=[];for(let e=0,n=t.points.length;e<n;e++){let i=t.points[e];this.points.push(new bt().fromArray(i))}return this}}var sl=Object.freeze({__proto__:null,ArcCurve:fc,CatmullRomCurve3:mc,CubicBezierCurve:Ja,CubicBezierCurve3:gc,EllipseCurve:Lr,LineCurve:$a,LineCurve3:_c,QuadraticBezierCurve:Ka,QuadraticBezierCurve3:xc,SplineCurve:Qa});class vc extends Yn{constructor(){super(),this.type="CurvePath",this.curves=[],this.autoClose=!1,this.cacheLengths=null}add(t){this.curves.push(t)}closePath(){let t=this.curves[0].getPoint(0),e=this.curves[this.curves.length-1].getPoint(1);if(!t.equals(e)){let n=t.isVector2===!0?"LineCurve":"LineCurve3";this.curves.push(new sl[n](e,t))}return this}getPoint(t,e){let n=t*this.getLength(),i=this.getCurveLengths(),s=0;while(s<i.length){if(i[s]>=n){let r=i[s]-n,a=this.curves[s],o=a.getLength(),l=o===0?0:1-r/o;return a.getPointAt(l,e)}s++}return null}getLength(){let t=this.getCurveLengths();return t[t.length-1]}updateArcLengths(){this.needsUpdate=!0,this.cacheLengths=null,this.getCurveLengths()}getCurveLengths(){if(this.cacheLengths&&this.cacheLengths.length===this.curves.length)return this.cacheLengths;let t=[],e=0;for(let n=0,i=this.curves.length;n<i;n++)e+=this.curves[n].getLength(),t.push(e);return this.cacheLengths=t,t}getSpacedPoints(t=40){let e=[];for(let n=0;n<=t;n++)e.push(this.getPoint(n/t));if(this.autoClose)e.push(e[0]);return e}getPoints(t=12){let e=[],n;for(let i=0,s=this.curves;i<s.length;i++){let r=s[i],a=r.isEllipseCurve?t*2:r.isLineCurve||r.isLineCurve3?1:r.isSplineCurve?t*r.points.length:t,o=r.getPoints(a);for(let l=0;l<o.length;l++){let c=o[l];if(n&&n.equals(c))continue;e.push(c),n=c}}if(this.autoClose&&e.length>1&&!e[e.length-1].equals(e[0]))e.push(e[0]);return e}copy(t){super.copy(t),this.curves=[];for(let e=0,n=t.curves.length;e<n;e++){let i=t.curves[e];this.curves.push(i.clone())}return this.autoClose=t.autoClose,this.cacheLengths=null,this}toJSON(){let t=super.toJSON();t.autoClose=this.autoClose,t.curves=[];for(let e=0,n=this.curves.length;e<n;e++){let i=this.curves[e];t.curves.push(i.toJSON())}return t}fromJSON(t){super.fromJSON(t),this.autoClose=t.autoClose,this.curves=[];for(let e=0,n=t.curves.length;e<n;e++){let i=t.curves[e];this.curves.push(new sl[i.type]().fromJSON(i))}return this.cacheLengths=null,this}}class wa extends vc{constructor(t){if(super(),this.type="Path",this.currentPoint=new bt,t)this.setFromPoints(t)}setFromPoints(t){this.moveTo(t[0].x,t[0].y);for(let e=1,n=t.length;e<n;e++)this.lineTo(t[e].x,t[e].y);return this}moveTo(t,e){return this.currentPoint.set(t,e),this}lineTo(t,e){let n=new $a(this.currentPoint.clone(),new bt(t,e));return this.curves.push(n),this.currentPoint.set(t,e),this}quadraticCurveTo(t,e,n,i){let s=new Ka(this.currentPoint.clone(),new bt(t,e),new bt(n,i));return this.curves.push(s),this.currentPoint.set(n,i),this}bezierCurveTo(t,e,n,i,s,r){let a=new Ja(this.currentPoint.clone(),new bt(t,e),new bt(n,i),new bt(s,r));return this.curves.push(a),this.currentPoint.set(s,r),this}splineThru(t){let e=[this.currentPoint.clone()].concat(t),n=new Qa(e);return this.curves.push(n),this.currentPoint.copy(t[t.length-1]),this}arc(t,e,n,i,s,r){let a=this.currentPoint.x,o=this.currentPoint.y;return this.absarc(t+a,e+o,n,i,s,r),this}absarc(t,e,n,i,s,r){return this.absellipse(t,e,n,n,i,s,r),this}ellipse(t,e,n,i,s,r,a,o){let l=this.currentPoint.x,c=this.currentPoint.y;return this.absellipse(t+l,e+c,n,i,s,r,a,o),this}absellipse(t,e,n,i,s,r,a,o){let l=new Lr(t,e,n,i,s,r,a,o);if(this.curves.length>0){let u=l.getPoint(0);if(!u.equals(this.currentPoint))this.lineTo(u.x,u.y)}this.curves.push(l);let c=l.getPoint(1);return this.currentPoint.copy(c),this}copy(t){return super.copy(t),this.currentPoint.copy(t.currentPoint),this}toJSON(){let t=super.toJSON();return t.currentPoint=this.currentPoint.toArray(),t}fromJSON(t){return super.fromJSON(t),this.currentPoint.fromArray(t.currentPoint),this}}class Js extends wa{constructor(t){super(t),this.uuid=Ys(),this.type="Shape",this.holes=[]}getPointsHoles(t){let e=[];for(let n=0,i=this.holes.length;n<i;n++)e[n]=this.holes[n].getPoints(t);return e}extractPoints(t){return{shape:this.getPoints(t),holes:this.getPointsHoles(t)}}copy(t){super.copy(t),this.holes=[];for(let e=0,n=t.holes.length;e<n;e++){let i=t.holes[e];this.holes.push(i.clone())}return this}toJSON(){let t=super.toJSON();t.uuid=this.uuid,t.holes=[];for(let e=0,n=this.holes.length;e<n;e++){let i=this.holes[e];t.holes.push(i.toJSON())}return t}fromJSON(t){super.fromJSON(t),this.uuid=t.uuid,this.holes=[];for(let e=0,n=t.holes.length;e<n;e++){let i=t.holes[e];this.holes.push(new wa().fromJSON(i))}return this}}function Ep(t,e,n=2){let i=e&&e.length,s=i?e[0]*n:t.length,r=ed(t,0,s,n,!0),a=[];if(!r||r.next===r.prev)return a;let o,l,c;if(i)r=Cp(t,e,r,n);if(t.length>80*n){o=t[0],l=t[1];let u=o,d=l;for(let h=n;h<s;h+=n){let f=t[h],g=t[h+1];if(f<o)o=f;if(g<l)l=g;if(f>u)u=f;if(g>d)d=g}c=Math.max(u-o,d-l),c=c!==0?32767/c:0}return gr(r,a,n,o,l,c,0),a}function ed(t,e,n,i,s){let r;if(s===kp(t,e,n,i)>0)for(let a=e;a<n;a+=i)r=Wh(a/i|0,t[a],t[a+1],r);else for(let a=n-i;a>=e;a-=i)r=Wh(a/i|0,t[a],t[a+1],r);if(r&&zs(r,r.next))xr(r),r=r.next;return r}function is(t,e){if(!t)return t;if(!e)e=t;let n=t,i;do if(i=!1,!n.steiner&&(zs(n,n.next)||qe(n.prev,n,n.next)===0)){if(xr(n),n=e=n.prev,n===n.next)break;i=!0}else n=n.next;while(i||n!==e);return e}function gr(t,e,n,i,s,r,a){if(!t)return;if(!a&&r)Dp(t,i,s,r);let o=t;while(t.prev!==t.next){let l=t.prev,c=t.next;if(r?wp(t,i,s,r):Tp(t)){e.push(l.i,t.i,c.i),xr(t),t=c.next,o=c.next;continue}if(t=c,t===o){if(!a)gr(is(t),e,n,i,s,r,1);else if(a===1)t=Ap(is(t),e),gr(t,e,n,i,s,r,2);else if(a===2)Rp(t,e,n,i,s,r);break}}}function Tp(t){let e=t.prev,n=t,i=t.next;if(qe(e,n,i)>=0)return!1;let s=e.x,r=n.x,a=i.x,o=e.y,l=n.y,c=i.y,u=Math.min(s,r,a),d=Math.min(o,l,c),h=Math.max(s,r,a),f=Math.max(o,l,c),g=i.next;while(g!==e){if(g.x>=u&&g.x<=h&&g.y>=d&&g.y<=f&&dr(s,o,r,l,a,c,g.x,g.y)&&qe(g.prev,g,g.next)>=0)return!1;g=g.next}return!0}function wp(t,e,n,i){let s=t.prev,r=t,a=t.next;if(qe(s,r,a)>=0)return!1;let o=s.x,l=r.x,c=a.x,u=s.y,d=r.y,h=a.y,f=Math.min(o,l,c),g=Math.min(u,d,h),S=Math.max(o,l,c),p=Math.max(u,d,h),m=rl(f,g,e,n,i),T=rl(S,p,e,n,i),{prevZ:w,nextZ:b}=t;while(w&&w.z>=m&&b&&b.z<=T){if(w.x>=f&&w.x<=S&&w.y>=g&&w.y<=p&&w!==s&&w!==a&&dr(o,u,l,d,c,h,w.x,w.y)&&qe(w.prev,w,w.next)>=0)return!1;if(w=w.prevZ,b.x>=f&&b.x<=S&&b.y>=g&&b.y<=p&&b!==s&&b!==a&&dr(o,u,l,d,c,h,b.x,b.y)&&qe(b.prev,b,b.next)>=0)return!1;b=b.nextZ}while(w&&w.z>=m){if(w.x>=f&&w.x<=S&&w.y>=g&&w.y<=p&&w!==s&&w!==a&&dr(o,u,l,d,c,h,w.x,w.y)&&qe(w.prev,w,w.next)>=0)return!1;w=w.prevZ}while(b&&b.z<=T){if(b.x>=f&&b.x<=S&&b.y>=g&&b.y<=p&&b!==s&&b!==a&&dr(o,u,l,d,c,h,b.x,b.y)&&qe(b.prev,b,b.next)>=0)return!1;b=b.nextZ}return!0}function Ap(t,e){let n=t;do{let i=n.prev,s=n.next.next;if(!zs(i,s)&&id(i,n,n.next,s)&&_r(i,s)&&_r(s,i))e.push(i.i,n.i,s.i),xr(n),xr(n.next),n=t=s;n=n.next}while(n!==t);return is(n)}function Rp(t,e,n,i,s,r){let a=t;do{let o=a.next.next;while(o!==a.prev){if(a.i!==o.i&&Op(a,o)){let l=sd(a,o);a=is(a,a.next),l=is(l,l.next),gr(a,e,n,i,s,r,0),gr(l,e,n,i,s,r,0);return}o=o.next}a=a.next}while(a!==t)}function Cp(t,e,n,i){let s=[];for(let r=0,a=e.length;r<a;r++){let o=e[r]*i,l=r<a-1?e[r+1]*i:t.length,c=ed(t,o,l,i,!1);if(c===c.next)c.steiner=!0;s.push(Fp(c))}s.sort(Ip);for(let r=0;r<s.length;r++)n=Pp(s[r],n);return n}function Ip(t,e){let n=t.x-e.x;if(n===0){if(n=t.y-e.y,n===0){let i=(t.next.y-t.y)/(t.next.x-t.x),s=(e.next.y-e.y)/(e.next.x-e.x);n=i-s}}return n}function Pp(t,e){let n=Lp(t,e);if(!n)return e;let i=sd(n,t);return is(i,i.next),is(n,n.next)}function Lp(t,e){let n=e,{x:i,y:s}=t,r=-1/0,a;if(zs(t,n))return n;do{if(zs(t,n.next))return n.next;else if(s<=n.y&&s>=n.next.y&&n.next.y!==n.y){let d=n.x+(s-n.y)*(n.next.x-n.x)/(n.next.y-n.y);if(d<=i&&d>r){if(r=d,a=n.x<n.next.x?n:n.next,d===i)return a}}n=n.next}while(n!==e);if(!a)return null;let o=a,l=a.x,c=a.y,u=1/0;n=a;do{if(i>=n.x&&n.x>=l&&i!==n.x&&nd(s<c?i:r,s,l,c,s<c?r:i,s,n.x,n.y)){let d=Math.abs(s-n.y)/(i-n.x);if(_r(n,t)&&(d<u||d===u&&(n.x>a.x||n.x===a.x&&Np(a,n))))a=n,u=d}n=n.next}while(n!==o);return a}function Np(t,e){return qe(t.prev,t,e.prev)<0&&qe(e.next,t,t.next)<0}function Dp(t,e,n,i){let s=t;do{if(s.z===0)s.z=rl(s.x,s.y,e,n,i);s.prevZ=s.prev,s.nextZ=s.next,s=s.next}while(s!==t);s.prevZ.nextZ=null,s.prevZ=null,Up(s)}function Up(t){let e,n=1;do{let i=t,s;t=null;let r=null;e=0;while(i){e++;let a=i,o=0;for(let c=0;c<n;c++)if(o++,a=a.nextZ,!a)break;let l=n;while(o>0||l>0&&a){if(o!==0&&(l===0||!a||i.z<=a.z))s=i,i=i.nextZ,o--;else s=a,a=a.nextZ,l--;if(r)r.nextZ=s;else t=s;s.prevZ=r,r=s}i=a}r.nextZ=null,n*=2}while(e>1);return t}function rl(t,e,n,i,s){return t=(t-n)*s|0,e=(e-i)*s|0,t=(t|t<<8)&16711935,t=(t|t<<4)&252645135,t=(t|t<<2)&858993459,t=(t|t<<1)&1431655765,e=(e|e<<8)&16711935,e=(e|e<<4)&252645135,e=(e|e<<2)&858993459,e=(e|e<<1)&1431655765,t|e<<1}function Fp(t){let e=t,n=t;do{if(e.x<n.x||e.x===n.x&&e.y<n.y)n=e;e=e.next}while(e!==t);return n}function nd(t,e,n,i,s,r,a,o){return(s-a)*(e-o)>=(t-a)*(r-o)&&(t-a)*(i-o)>=(n-a)*(e-o)&&(n-a)*(r-o)>=(s-a)*(i-o)}function dr(t,e,n,i,s,r,a,o){return!(t===a&&e===o)&&nd(t,e,n,i,s,r,a,o)}function Op(t,e){return t.next.i!==e.i&&t.prev.i!==e.i&&!Bp(t,e)&&(_r(t,e)&&_r(e,t)&&zp(t,e)&&(qe(t.prev,t,e.prev)||qe(t,e.prev,e))||zs(t,e)&&qe(t.prev,t,t.next)>0&&qe(e.prev,e,e.next)>0)}function qe(t,e,n){return(e.y-t.y)*(n.x-e.x)-(e.x-t.x)*(n.y-e.y)}function zs(t,e){return t.x===e.x&&t.y===e.y}function id(t,e,n,i){let s=Ma(qe(t,e,n)),r=Ma(qe(t,e,i)),a=Ma(qe(n,i,t)),o=Ma(qe(n,i,e));if(s!==r&&a!==o)return!0;if(s===0&&ya(t,n,e))return!0;if(r===0&&ya(t,i,e))return!0;if(a===0&&ya(n,t,i))return!0;if(o===0&&ya(n,e,i))return!0;return!1}function ya(t,e,n){return e.x<=Math.max(t.x,n.x)&&e.x>=Math.min(t.x,n.x)&&e.y<=Math.max(t.y,n.y)&&e.y>=Math.min(t.y,n.y)}function Ma(t){return t>0?1:t<0?-1:0}function Bp(t,e){let n=t;do{if(n.i!==t.i&&n.next.i!==t.i&&n.i!==e.i&&n.next.i!==e.i&&id(n,n.next,t,e))return!0;n=n.next}while(n!==t);return!1}function _r(t,e){return qe(t.prev,t,t.next)<0?qe(t,e,t.next)>=0&&qe(t,t.prev,e)>=0:qe(t,e,t.prev)<0||qe(t,t.next,e)<0}function zp(t,e){let n=t,i=!1,s=(t.x+e.x)/2,r=(t.y+e.y)/2;do{if(n.y>r!==n.next.y>r&&n.next.y!==n.y&&s<(n.next.x-n.x)*(r-n.y)/(n.next.y-n.y)+n.x)i=!i;n=n.next}while(n!==t);return i}function sd(t,e){let n=al(t.i,t.x,t.y),i=al(e.i,e.x,e.y),s=t.next,r=e.prev;return t.next=e,e.prev=t,n.next=s,s.prev=n,i.next=n,n.prev=i,r.next=i,i.prev=r,i}function Wh(t,e,n,i){let s=al(t,e,n);if(!i)s.prev=s,s.next=s;else s.next=i.next,s.prev=i,i.next.prev=s,i.next=s;return s}function xr(t){if(t.next.prev=t.prev,t.prev.next=t.next,t.prevZ)t.prevZ.nextZ=t.nextZ;if(t.nextZ)t.nextZ.prevZ=t.prevZ}function al(t,e,n){return{i:t,x:e,y:n,prev:null,next:null,z:0,prevZ:null,nextZ:null,steiner:!1}}function kp(t,e,n,i){let s=0;for(let r=e,a=n-i;r<n;r+=i)s+=(t[a]-t[r])*(t[r+1]+t[a+1]),a=r;return s}class rd{static triangulate(t,e,n=2){return Ep(t,e,n)}}class pi{static area(t){let e=t.length,n=0;for(let i=e-1,s=0;s<e;i=s++)n+=t[i].x*t[s].y-t[s].x*t[i].y;return n*.5}static isClockWise(t){return pi.area(t)<0}static triangulateShape(t,e){let n=[],i=[],s=[];Xh(t),qh(n,t);let r=t.length;e.forEach(Xh);for(let o=0;o<e.length;o++)i.push(r),r+=e[o].length,qh(n,e[o]);let a=rd.triangulate(n,i);for(let o=0;o<a.length;o+=3)s.push(a.slice(o,o+3));return s}}function Xh(t){let e=t.length;if(e>2&&t[e-1].equals(t[0]))t.pop()}function qh(t,e){for(let n=0;n<e.length;n++)t.push(e[n].x),t.push(e[n].y)}class Nr extends pn{constructor(t=new Js([new bt(.5,.5),new bt(-.5,.5),new bt(-.5,-.5),new bt(.5,-.5)]),e={}){super(),this.type="ExtrudeGeometry",this.parameters={shapes:t,options:e},t=Array.isArray(t)?t:[t];let n=this,i=[],s=[];for(let a=0,o=t.length;a<o;a++){let l=t[a];r(l)}this.setAttribute("position",new en(i,3)),this.setAttribute("uv",new en(s,2)),this.computeVertexNormals();function r(a){let o=[],l=e.curveSegments!==void 0?e.curveSegments:12,c=e.steps!==void 0?e.steps:1,u=e.depth!==void 0?e.depth:1,d=e.bevelEnabled!==void 0?e.bevelEnabled:!0,h=e.bevelThickness!==void 0?e.bevelThickness:.2,f=e.bevelSize!==void 0?e.bevelSize:h-.1,g=e.bevelOffset!==void 0?e.bevelOffset:0,S=e.bevelSegments!==void 0?e.bevelSegments:3,p=e.extrudePath,m=e.UVGenerator!==void 0?e.UVGenerator:Gp,T,w=!1,b,C,D,_;if(p){T=p.getSpacedPoints(c),w=!0,d=!1;let dt=p.isCatmullRomCurve3?p.closed:!1;b=p.computeFrenetFrames(c,dt),C=new B,D=new B,_=new B}if(!d)S=0,h=0,f=0,g=0;let M=a.extractPoints(l),{shape:P,holes:V}=M;if(!pi.isClockWise(P)){P=P.reverse();for(let dt=0,vt=V.length;dt<vt;dt++){let St=V[dt];if(pi.isClockWise(St))V[dt]=St.reverse()}}function W(dt){let Nt=dt[0];for(let gt=1;gt<=dt.length;gt++){let Vt=gt%dt.length,Ot=dt[Vt],Qt=Ot.x-Nt.x,he=Ot.y-Nt.y,Ae=Qt*Qt+he*he,O=Math.max(Math.abs(Ot.x),Math.abs(Ot.y),Math.abs(Nt.x),Math.abs(Nt.y)),$e=10000000000000001e-36*O*O;if(Ae<=$e){dt.splice(Vt,1),gt--;continue}Nt=Ot}}W(P),V.forEach(W);let rt=V.length,I=P;for(let dt=0;dt<rt;dt++){let vt=V[dt];P=P.concat(vt)}function Y(dt,vt,St){if(!vt)ee("ExtrudeGeometry: vec does not exist");return dt.clone().addScaledVector(vt,St)}let j=P.length;function k(dt,vt,St){let Nt,gt,Vt,Ot=dt.x-vt.x,Qt=dt.y-vt.y,he=St.x-dt.x,Ae=St.y-dt.y,O=Ot*Ot+Qt*Qt,$e=Ot*Ae-Qt*he;if(Math.abs($e)>Number.EPSILON){let se=Math.sqrt(O),He=Math.sqrt(he*he+Ae*Ae),At=vt.x-Qt/se,Ce=vt.y+Ot/se,Jt=St.x-Ae/He,ne=St.y+he/He,Ve=((Jt-At)*Ae-(ne-Ce)*he)/(Ot*Ae-Qt*he);Nt=At+Ot*Ve-dt.x,gt=Ce+Qt*Ve-dt.y;let E=Nt*Nt+gt*gt;if(E<=2)return new bt(Nt,gt);else Vt=Math.sqrt(E/2)}else{let se=!1;if(Ot>Number.EPSILON){if(he>Number.EPSILON)se=!0}else if(Ot<-Number.EPSILON){if(he<-Number.EPSILON)se=!0}else if(Math.sign(Qt)===Math.sign(Ae))se=!0;if(se)Nt=-Qt,gt=Ot,Vt=Math.sqrt(O);else Nt=Ot,gt=Qt,Vt=Math.sqrt(O/2)}return new bt(Nt/Vt,gt/Vt)}let J=[];for(let dt=0,vt=I.length,St=vt-1,Nt=dt+1;dt<vt;dt++,St++,Nt++){if(St===vt)St=0;if(Nt===vt)Nt=0;J[dt]=k(I[dt],I[St],I[Nt])}let nt=[],ot,pt=J.concat();for(let dt=0,vt=rt;dt<vt;dt++){let St=V[dt];ot=[];for(let Nt=0,gt=St.length,Vt=gt-1,Ot=Nt+1;Nt<gt;Nt++,Vt++,Ot++){if(Vt===gt)Vt=0;if(Ot===gt)Ot=0;ot[Nt]=k(St[Nt],St[Vt],St[Ot])}nt.push(ot),pt=pt.concat(ot)}let Ft;if(S===0)Ft=pi.triangulateShape(I,V);else{let dt=[],vt=[];for(let St=0;St<S;St++){let Nt=St/S,gt=h*Math.cos(Nt*Math.PI/2),Vt=f*Math.sin(Nt*Math.PI/2)+g;for(let Ot=0,Qt=I.length;Ot<Qt;Ot++){let he=Y(I[Ot],J[Ot],Vt);if(Ut(he.x,he.y,-gt),Nt===0)dt.push(he)}for(let Ot=0,Qt=rt;Ot<Qt;Ot++){let he=V[Ot];ot=nt[Ot];let Ae=[];for(let O=0,$e=he.length;O<$e;O++){let se=Y(he[O],ot[O],Vt);if(Ut(se.x,se.y,-gt),Nt===0)Ae.push(se)}if(Nt===0)vt.push(Ae)}}Ft=pi.triangulateShape(dt,vt)}let ct=Ft.length,mt=f+g;for(let dt=0;dt<j;dt++){let vt=d?Y(P[dt],pt[dt],mt):P[dt];if(!w)Ut(vt.x,vt.y,0);else D.copy(b.normals[0]).multiplyScalar(vt.x),C.copy(b.binormals[0]).multiplyScalar(vt.y),_.copy(T[0]).add(D).add(C),Ut(_.x,_.y,_.z)}for(let dt=1;dt<=c;dt++)for(let vt=0;vt<j;vt++){let St=d?Y(P[vt],pt[vt],mt):P[vt];if(!w)Ut(St.x,St.y,u/c*dt);else D.copy(b.normals[dt]).multiplyScalar(St.x),C.copy(b.binormals[dt]).multiplyScalar(St.y),_.copy(T[dt]).add(D).add(C),Ut(_.x,_.y,_.z)}for(let dt=S-1;dt>=0;dt--){let vt=dt/S,St=h*Math.cos(vt*Math.PI/2),Nt=f*Math.sin(vt*Math.PI/2)+g;for(let gt=0,Vt=I.length;gt<Vt;gt++){let Ot=Y(I[gt],J[gt],Nt);Ut(Ot.x,Ot.y,u+St)}for(let gt=0,Vt=V.length;gt<Vt;gt++){let Ot=V[gt];ot=nt[gt];for(let Qt=0,he=Ot.length;Qt<he;Qt++){let Ae=Y(Ot[Qt],ot[Qt],Nt);if(!w)Ut(Ae.x,Ae.y,u+St);else Ut(Ae.x,Ae.y+T[c-1].y,T[c-1].x+St)}}}Bt(),$t();function Bt(){let dt=i.length/3;if(d){let vt=0,St=j*vt;for(let Nt=0;Nt<ct;Nt++){let gt=Ft[Nt];xe(gt[2]+St,gt[1]+St,gt[0]+St)}vt=c+S*2,St=j*vt;for(let Nt=0;Nt<ct;Nt++){let gt=Ft[Nt];xe(gt[0]+St,gt[1]+St,gt[2]+St)}}else{for(let vt=0;vt<ct;vt++){let St=Ft[vt];xe(St[2],St[1],St[0])}for(let vt=0;vt<ct;vt++){let St=Ft[vt];xe(St[0]+j*c,St[1]+j*c,St[2]+j*c)}}n.addGroup(dt,i.length/3-dt,0)}function $t(){let dt=i.length/3,vt=0;Yt(I,vt),vt+=I.length;for(let St=0,Nt=V.length;St<Nt;St++){let gt=V[St];Yt(gt,vt),vt+=gt.length}n.addGroup(dt,i.length/3-dt,1)}function Yt(dt,vt){let St=dt.length;while(--St>=0){let Nt=St,gt=St-1;if(gt<0)gt=dt.length-1;for(let Vt=0,Ot=c+S*2;Vt<Ot;Vt++){let Qt=j*Vt,he=j*(Vt+1),Ae=vt+Nt+Qt,O=vt+gt+Qt,$e=vt+gt+he,se=vt+Nt+he;le(Ae,O,$e,se)}}}function Ut(dt,vt,St){o.push(dt),o.push(vt),o.push(St)}function xe(dt,vt,St){Kt(dt),Kt(vt),Kt(St);let Nt=i.length/3,gt=m.generateTopUV(n,i,Nt-3,Nt-2,Nt-1);de(gt[0]),de(gt[1]),de(gt[2])}function le(dt,vt,St,Nt){Kt(dt),Kt(vt),Kt(Nt),Kt(vt),Kt(St),Kt(Nt);let gt=i.length/3,Vt=m.generateSideWallUV(n,i,gt-6,gt-3,gt-2,gt-1);de(Vt[0]),de(Vt[1]),de(Vt[3]),de(Vt[1]),de(Vt[2]),de(Vt[3])}function Kt(dt){i.push(o[dt*3+0]),i.push(o[dt*3+1]),i.push(o[dt*3+2])}function de(dt){s.push(dt.x),s.push(dt.y)}}}copy(t){return super.copy(t),this.parameters=Object.assign({},t.parameters),this}toJSON(){let t=super.toJSON(),e=this.parameters.shapes,n=this.parameters.options;return Hp(e,n,t)}static fromJSON(t,e){let n=[];for(let s=0,r=t.shapes.length;s<r;s++){let a=e[t.shapes[s]];n.push(a)}let i=t.options.extrudePath;if(i!==void 0)t.options.extrudePath=new sl[i.type]().fromJSON(i);return new Nr(n,t.options)}}var Gp={generateTopUV:function(t,e,n,i,s){let r=e[n*3],a=e[n*3+1],o=e[i*3],l=e[i*3+1],c=e[s*3],u=e[s*3+1];return[new bt(r,a),new bt(o,l),new bt(c,u)]},generateSideWallUV:function(t,e,n,i,s,r){let a=e[n*3],o=e[n*3+1],l=e[n*3+2],c=e[i*3],u=e[i*3+1],d=e[i*3+2],h=e[s*3],f=e[s*3+1],g=e[s*3+2],S=e[r*3],p=e[r*3+1],m=e[r*3+2];if(Math.abs(o-u)<Math.abs(a-c))return[new bt(a,1-l),new bt(c,1-d),new bt(h,1-g),new bt(S,1-m)];else return[new bt(o,1-l),new bt(u,1-d),new bt(f,1-g),new bt(p,1-m)]}};function Hp(t,e,n){if(n.shapes=[],Array.isArray(t))for(let i=0,s=t.length;i<s;i++){let r=t[i];n.shapes.push(r.uuid)}else n.shapes.push(t.uuid);if(n.options=Object.assign({},e),e.extrudePath!==void 0)n.options.extrudePath=e.extrudePath.toJSON();return n}class us extends pn{constructor(t=1,e=1,n=1,i=1){super(),this.type="PlaneGeometry",this.parameters={width:t,height:e,widthSegments:n,heightSegments:i};let s=t/2,r=e/2,a=Math.floor(n),o=Math.floor(i),l=a+1,c=o+1,u=t/a,d=e/o,h=[],f=[],g=[],S=[];for(let p=0;p<c;p++){let m=p*d-r;for(let T=0;T<l;T++){let w=T*u-s;f.push(w,-m,0),g.push(0,0,1),S.push(T/a),S.push(1-p/o)}}for(let p=0;p<o;p++)for(let m=0;m<a;m++){let T=m+l*p,w=m+l*(p+1),b=m+1+l*(p+1),C=m+1+l*p;h.push(T,w,C),h.push(w,b,C)}this.setIndex(h),this.setAttribute("position",new en(f,3)),this.setAttribute("normal",new en(g,3)),this.setAttribute("uv",new en(S,2))}copy(t){return super.copy(t),this.parameters=Object.assign({},t.parameters),this}static fromJSON(t){return new us(t.width,t.height,t.widthSegments,t.heightSegments)}}class Dr extends pn{constructor(t=.5,e=1,n=32,i=1,s=0,r=Math.PI*2){super(),this.type="RingGeometry",this.parameters={innerRadius:t,outerRadius:e,thetaSegments:n,phiSegments:i,thetaStart:s,thetaLength:r},n=Math.max(3,n),i=Math.max(1,i);let a=[],o=[],l=[],c=[],u=t,d=(e-t)/i,h=new B,f=new bt;for(let g=0;g<=i;g++){for(let S=0;S<=n;S++){let p=s+S/n*r;h.x=u*Math.cos(p),h.y=u*Math.sin(p),o.push(h.x,h.y,h.z),l.push(0,0,1),f.x=(h.x/e+1)/2,f.y=(h.y/e+1)/2,c.push(f.x,f.y)}u+=d}for(let g=0;g<i;g++){let S=g*(n+1);for(let p=0;p<n;p++){let m=p+S,T=m,w=m+n+1,b=m+n+2,C=m+1;a.push(T,w,C),a.push(w,b,C)}}this.setIndex(a),this.setAttribute("position",new en(o,3)),this.setAttribute("normal",new en(l,3)),this.setAttribute("uv",new en(c,2))}copy(t){return super.copy(t),this.parameters=Object.assign({},t.parameters),this}static fromJSON(t){return new Dr(t.innerRadius,t.outerRadius,t.thetaSegments,t.phiSegments,t.thetaStart,t.thetaLength)}}class Ur extends pn{constructor(t=new Js([new bt(0,.5),new bt(-.5,-.5),new bt(.5,-.5)]),e=12){super(),this.type="ShapeGeometry",this.parameters={shapes:t,curveSegments:e};let n=[],i=[],s=[],r=[],a=0,o=0;if(Array.isArray(t)===!1)l(t);else for(let c=0;c<t.length;c++)l(t[c]),this.addGroup(a,o,c),a+=o,o=0;this.setIndex(n),this.setAttribute("position",new en(i,3)),this.setAttribute("normal",new en(s,3)),this.setAttribute("uv",new en(r,2));function l(c){let u=i.length/3,d=c.extractPoints(e),{shape:h,holes:f}=d;if(pi.isClockWise(h)===!1)h=h.reverse();for(let S=0,p=f.length;S<p;S++){let m=f[S];if(pi.isClockWise(m)===!0)f[S]=m.reverse()}let g=pi.triangulateShape(h,f);for(let S=0,p=f.length;S<p;S++){let m=f[S];h=h.concat(m)}for(let S=0,p=h.length;S<p;S++){let m=h[S];i.push(m.x,m.y,0),s.push(0,0,1),r.push(m.x,m.y)}for(let S=0,p=g.length;S<p;S++){let m=g[S],T=m[0]+u,w=m[1]+u,b=m[2]+u;n.push(T,w,b),o+=3}}}copy(t){return super.copy(t),this.parameters=Object.assign({},t.parameters),this}toJSON(){let t=super.toJSON(),e=this.parameters.shapes;return Vp(e,t)}static fromJSON(t,e){let n=[];for(let i=0,s=t.shapes.length;i<s;i++){let r=e[t.shapes[i]];n.push(r)}return new Ur(n,t.curveSegments)}}function Vp(t,e){if(e.shapes=[],Array.isArray(t))for(let n=0,i=t.length;n<i;n++){let s=t[n];e.shapes.push(s.uuid)}else e.shapes.push(t.uuid);return e}function ds(t){let e={};for(let n in t){e[n]={};for(let i in t[n]){let s=t[n][i];if(Yh(s))if(s.isRenderTargetTexture)te("UniformsUtils: Textures of render targets cannot be cloned via cloneUniforms() or mergeUniforms()."),e[n][i]=null;else e[n][i]=s.clone();else if(Array.isArray(s))if(Yh(s[0])){let r=[];for(let a=0,o=s.length;a<o;a++)r[a]=s[a].clone();e[n][i]=r}else e[n][i]=s.slice();else e[n][i]=s}}return e}function vn(t){let e={};for(let n=0;n<t.length;n++){let i=ds(t[n]);for(let s in i)e[s]=i[s]}return e}function Yh(t){return t&&(t.isColor||t.isMatrix3||t.isMatrix4||t.isVector2||t.isVector3||t.isVector4||t.isTexture||t.isQuaternion)}function Wp(t){let e=[];for(let n=0;n<t.length;n++)e.push(t[n].clone());return e}function yc(t){let e=t.getRenderTarget();if(e===null)return t.outputColorSpace;if(e.isXRRenderTarget===!0)return e.texture.colorSpace;return Se.workingColorSpace}var ad={clone:ds,merge:vn},Xp=`void main() {
	gl_Position = projectionMatrix * modelViewMatrix * vec4( position, 1.0 );
}`,qp=`void main() {
	gl_FragColor = vec4( 1.0, 0.0, 0.0, 1.0 );
}`;class si extends Pi{constructor(t){if(super(),this.isShaderMaterial=!0,this.type="ShaderMaterial",this.defines={},this.uniforms={},this.uniformsGroups=[],this.vertexShader=Xp,this.fragmentShader=qp,this.linewidth=1,this.wireframe=!1,this.wireframeLinewidth=1,this.fog=!1,this.lights=!1,this.clipping=!1,this.forceSinglePass=!0,this.extensions={clipCullDistance:!1,multiDraw:!1},this.defaultAttributeValues={color:[1,1,1],uv:[0,0],uv1:[0,0]},this.index0AttributeName=void 0,this.uniformsNeedUpdate=!1,this.glslVersion=null,t!==void 0)this.setValues(t)}copy(t){return super.copy(t),this.fragmentShader=t.fragmentShader,this.vertexShader=t.vertexShader,this.uniforms=ds(t.uniforms),this.uniformsGroups=Wp(t.uniformsGroups),this.defines=Object.assign({},t.defines),this.wireframe=t.wireframe,this.wireframeLinewidth=t.wireframeLinewidth,this.fog=t.fog,this.lights=t.lights,this.clipping=t.clipping,this.extensions=Object.assign({},t.extensions),this.glslVersion=t.glslVersion,this.defaultAttributeValues=Object.assign({},t.defaultAttributeValues),this.index0AttributeName=t.index0AttributeName,this.uniformsNeedUpdate=t.uniformsNeedUpdate,this}toJSON(t){let e=super.toJSON(t);e.glslVersion=this.glslVersion,e.uniforms={};for(let i in this.uniforms){let r=this.uniforms[i].value;if(r&&r.isTexture)e.uniforms[i]={type:"t",value:r.toJSON(t).uuid};else if(r&&r.isColor)e.uniforms[i]={type:"c",value:r.getHex()};else if(r&&r.isVector2)e.uniforms[i]={type:"v2",value:r.toArray()};else if(r&&r.isVector3)e.uniforms[i]={type:"v3",value:r.toArray()};else if(r&&r.isVector4)e.uniforms[i]={type:"v4",value:r.toArray()};else if(r&&r.isMatrix3)e.uniforms[i]={type:"m3",value:r.toArray()};else if(r&&r.isMatrix4)e.uniforms[i]={type:"m4",value:r.toArray()};else e.uniforms[i]={value:r}}if(Object.keys(this.defines).length>0)e.defines=this.defines;e.vertexShader=this.vertexShader,e.fragmentShader=this.fragmentShader,e.lights=this.lights,e.clipping=this.clipping;let n={};for(let i in this.extensions)if(this.extensions[i]===!0)n[i]=!0;if(Object.keys(n).length>0)e.extensions=n;return e}fromJSON(t,e){if(super.fromJSON(t,e),t.uniforms!==void 0)for(let n in t.uniforms){let i=t.uniforms[n];switch(this.uniforms[n]={},i.type){case"t":this.uniforms[n].value=e[i.value]||null;break;case"c":this.uniforms[n].value=new ae().setHex(i.value);break;case"v2":this.uniforms[n].value=new bt().fromArray(i.value);break;case"v3":this.uniforms[n].value=new B().fromArray(i.value);break;case"v4":this.uniforms[n].value=new Ye().fromArray(i.value);break;case"m3":this.uniforms[n].value=new oe().fromArray(i.value);break;case"m4":this.uniforms[n].value=new Re().fromArray(i.value);break;default:this.uniforms[n].value=i.value}}if(t.defines!==void 0)this.defines=t.defines;if(t.vertexShader!==void 0)this.vertexShader=t.vertexShader;if(t.fragmentShader!==void 0)this.fragmentShader=t.fragmentShader;if(t.glslVersion!==void 0)this.glslVersion=t.glslVersion;if(t.extensions!==void 0)for(let n in t.extensions)this.extensions[n]=t.extensions[n];if(t.lights!==void 0)this.lights=t.lights;if(t.clipping!==void 0)this.clipping=t.clipping;return this}}class Mc extends si{constructor(t){super(t),this.isRawShaderMaterial=!0,this.type="RawShaderMaterial"}}class $s extends Pi{constructor(t){super(),this.isMeshStandardMaterial=!0,this.type="MeshStandardMaterial",this.defines={STANDARD:""},this.color=new ae(16777215),this.roughness=1,this.metalness=0,this.map=null,this.lightMap=null,this.lightMapIntensity=1,this.aoMap=null,this.aoMapIntensity=1,this.emissive=new ae(0),this.emissiveIntensity=1,this.emissiveMap=null,this.bumpMap=null,this.bumpScale=1,this.normalMap=null,this.normalMapType=0,this.normalScale=new bt(1,1),this.displacementMap=null,this.displacementScale=1,this.displacementBias=0,this.roughnessMap=null,this.metalnessMap=null,this.alphaMap=null,this.envMap=null,this.envMapRotation=new Un,this.envMapIntensity=1,this.wireframe=!1,this.wireframeLinewidth=1,this.wireframeLinecap="round",this.wireframeLinejoin="round",this.flatShading=!1,this.fog=!0,this.setValues(t)}copy(t){return super.copy(t),this.defines={STANDARD:""},this.color.copy(t.color),this.roughness=t.roughness,this.metalness=t.metalness,this.map=t.map,this.lightMap=t.lightMap,this.lightMapIntensity=t.lightMapIntensity,this.aoMap=t.aoMap,this.aoMapIntensity=t.aoMapIntensity,this.emissive.copy(t.emissive),this.emissiveMap=t.emissiveMap,this.emissiveIntensity=t.emissiveIntensity,this.bumpMap=t.bumpMap,this.bumpScale=t.bumpScale,this.normalMap=t.normalMap,this.normalMapType=t.normalMapType,this.normalScale.copy(t.normalScale),this.displacementMap=t.displacementMap,this.displacementScale=t.displacementScale,this.displacementBias=t.displacementBias,this.roughnessMap=t.roughnessMap,this.metalnessMap=t.metalnessMap,this.alphaMap=t.alphaMap,this.envMap=t.envMap,this.envMapRotation.copy(t.envMapRotation),this.envMapIntensity=t.envMapIntensity,this.wireframe=t.wireframe,this.wireframeLinewidth=t.wireframeLinewidth,this.wireframeLinecap=t.wireframeLinecap,this.wireframeLinejoin=t.wireframeLinejoin,this.flatShading=t.flatShading,this.fog=t.fog,this}}class Fr extends $s{constructor(t){super(),this.isMeshPhysicalMaterial=!0,this.defines={STANDARD:"",PHYSICAL:""},this.type="MeshPhysicalMaterial",this.anisotropyRotation=0,this.anisotropyMap=null,this.clearcoatMap=null,this.clearcoatRoughness=0,this.clearcoatRoughnessMap=null,this.clearcoatNormalScale=new bt(1,1),this.clearcoatNormalMap=null,this.diffuseRoughnessMap=null,this.ior=1.5,Object.defineProperty(this,"reflectivity",{get:function(){return _e(2.5*(this.ior-1)/(this.ior+1),0,1)},set:function(e){this.ior=(1+.4*e)/(1-.4*e)}}),this.iridescenceMap=null,this.iridescenceIOR=1.3,this.iridescenceThicknessMinimum=100,this.iridescenceThicknessMaximum=400,this.iridescenceThicknessMap=null,this.sheenColor=new ae(0),this.sheenColorMap=null,this.sheenRoughness=1,this.sheenRoughnessMap=null,this.transmissionMap=null,this.thickness=0,this.thicknessMap=null,this.attenuationDistance=1/0,this.attenuationColor=new ae(1,1,1),this.specularIntensity=1,this.specularIntensityMap=null,this.specularColor=new ae(1,1,1),this.specularColorMap=null,this._anisotropy=0,this._clearcoat=0,this._diffuseRoughness=0,this._dispersion=0,this._iridescence=0,this._retroreflectivity=0,this._sheen=0,this._transmission=0,this.setValues(t)}get anisotropy(){return this._anisotropy}set anisotropy(t){if(this._anisotropy>0!==t>0)this.version++;this._anisotropy=t}get clearcoat(){return this._clearcoat}set clearcoat(t){if(this._clearcoat>0!==t>0)this.version++;this._clearcoat=t}get diffuseRoughness(){return this._diffuseRoughness}set diffuseRoughness(t){if(this._diffuseRoughness>0!==t>0)this.version++;this._diffuseRoughness=t}get iridescence(){return this._iridescence}set iridescence(t){if(this._iridescence>0!==t>0)this.version++;this._iridescence=t}get dispersion(){return this._dispersion}set dispersion(t){if(this._dispersion>0!==t>0)this.version++;this._dispersion=t}get retroreflectivity(){return this._retroreflectivity}set retroreflectivity(t){if(this._retroreflectivity>0!==t>0)this.version++;this._retroreflectivity=t}get sheen(){return this._sheen}set sheen(t){if(this._sheen>0!==t>0)this.version++;this._sheen=t}get transmission(){return this._transmission}set transmission(t){if(this._transmission>0!==t>0)this.version++;this._transmission=t}get iridescenceThicknessRange(){return es('MeshPhysicalMaterial: The "iridescenceThicknessRange" property has been replaced by "iridescenceThicknessMinimum" and "iridescenceThicknessMaximum".'),[this.iridescenceThicknessMinimum,this.iridescenceThicknessMaximum]}set iridescenceThicknessRange(t){es('MeshPhysicalMaterial: The "iridescenceThicknessRange" property has been replaced by "iridescenceThicknessMinimum" and "iridescenceThicknessMaximum".'),this.iridescenceThicknessMinimum=t[0],this.iridescenceThicknessMaximum=t[1]}copy(t){return super.copy(t),this.defines={STANDARD:"",PHYSICAL:""},this.anisotropy=t.anisotropy,this.anisotropyRotation=t.anisotropyRotation,this.anisotropyMap=t.anisotropyMap,this.clearcoat=t.clearcoat,this.clearcoatMap=t.clearcoatMap,this.clearcoatRoughness=t.clearcoatRoughness,this.clearcoatRoughnessMap=t.clearcoatRoughnessMap,this.clearcoatNormalMap=t.clearcoatNormalMap,this.clearcoatNormalScale.copy(t.clearcoatNormalScale),this.diffuseRoughness=t.diffuseRoughness,this.diffuseRoughnessMap=t.diffuseRoughnessMap,this.dispersion=t.dispersion,this.ior=t.ior,this.iridescence=t.iridescence,this.iridescenceMap=t.iridescenceMap,this.iridescenceIOR=t.iridescenceIOR,this.iridescenceThicknessMinimum=t.iridescenceThicknessMinimum,this.iridescenceThicknessMaximum=t.iridescenceThicknessMaximum,this.iridescenceThicknessMap=t.iridescenceThicknessMap,this.retroreflectivity=t.retroreflectivity,this.sheen=t.sheen,this.sheenColor.copy(t.sheenColor),this.sheenColorMap=t.sheenColorMap,this.sheenRoughness=t.sheenRoughness,this.sheenRoughnessMap=t.sheenRoughnessMap,this.transmission=t.transmission,this.transmissionMap=t.transmissionMap,this.thickness=t.thickness,this.thicknessMap=t.thicknessMap,this.attenuationDistance=t.attenuationDistance,this.attenuationColor.copy(t.attenuationColor),this.specularIntensity=t.specularIntensity,this.specularIntensityMap=t.specularIntensityMap,this.specularColor.copy(t.specularColor),this.specularColorMap=t.specularColorMap,this}}class ja extends Pi{constructor(t){super(),this.isMeshLambertMaterial=!0,this.type="MeshLambertMaterial",this.color=new ae(16777215),this.map=null,this.lightMap=null,this.lightMapIntensity=1,this.aoMap=null,this.aoMapIntensity=1,this.emissive=new ae(0),this.emissiveIntensity=1,this.emissiveMap=null,this.bumpMap=null,this.bumpScale=1,this.normalMap=null,this.normalMapType=0,this.normalScale=new bt(1,1),this.displacementMap=null,this.displacementScale=1,this.displacementBias=0,this.specularMap=null,this.alphaMap=null,this.envMap=null,this.envMapRotation=new Un,this.combine=0,this.reflectivity=1,this.envMapIntensity=1,this.refractionRatio=.98,this.wireframe=!1,this.wireframeLinewidth=1,this.wireframeLinecap="round",this.wireframeLinejoin="round",this.flatShading=!1,this.fog=!0,this.setValues(t)}copy(t){return super.copy(t),this.color.copy(t.color),this.map=t.map,this.lightMap=t.lightMap,this.lightMapIntensity=t.lightMapIntensity,this.aoMap=t.aoMap,this.aoMapIntensity=t.aoMapIntensity,this.emissive.copy(t.emissive),this.emissiveMap=t.emissiveMap,this.emissiveIntensity=t.emissiveIntensity,this.bumpMap=t.bumpMap,this.bumpScale=t.bumpScale,this.normalMap=t.normalMap,this.normalMapType=t.normalMapType,this.normalScale.copy(t.normalScale),this.displacementMap=t.displacementMap,this.displacementScale=t.displacementScale,this.displacementBias=t.displacementBias,this.specularMap=t.specularMap,this.alphaMap=t.alphaMap,this.envMap=t.envMap,this.envMapRotation.copy(t.envMapRotation),this.combine=t.combine,this.reflectivity=t.reflectivity,this.envMapIntensity=t.envMapIntensity,this.refractionRatio=t.refractionRatio,this.wireframe=t.wireframe,this.wireframeLinewidth=t.wireframeLinewidth,this.wireframeLinecap=t.wireframeLinecap,this.wireframeLinejoin=t.wireframeLinejoin,this.flatShading=t.flatShading,this.fog=t.fog,this}}class Sc extends Pi{constructor(t){super(),this.isMeshDepthMaterial=!0,this.type="MeshDepthMaterial",this.depthPacking=3200,this.map=null,this.alphaMap=null,this.displacementMap=null,this.displacementScale=1,this.displacementBias=0,this.wireframe=!1,this.wireframeLinewidth=1,this.setValues(t)}copy(t){return super.copy(t),this.depthPacking=t.depthPacking,this.map=t.map,this.alphaMap=t.alphaMap,this.displacementMap=t.displacementMap,this.displacementScale=t.displacementScale,this.displacementBias=t.displacementBias,this.wireframe=t.wireframe,this.wireframeLinewidth=t.wireframeLinewidth,this}}class bc extends Pi{constructor(t){super(),this.isMeshDistanceMaterial=!0,this.type="MeshDistanceMaterial",this.map=null,this.alphaMap=null,this.displacementMap=null,this.displacementScale=1,this.displacementBias=0,this.setValues(t)}copy(t){return super.copy(t),this.map=t.map,this.alphaMap=t.alphaMap,this.displacementMap=t.displacementMap,this.displacementScale=t.displacementScale,this.displacementBias=t.displacementBias,this}}function Ns(t,e){if(!t||t.constructor===e)return t;if(typeof e.BYTES_PER_ELEMENT==="number")return new e(t);return Array.prototype.slice.call(t)}function Sa(t){return t!==void 0&&t.inTangents!==void 0&&t.outTangents!==void 0}class fs{constructor(t,e,n,i){this.parameterPositions=t,this._cachedIndex=0,this.resultBuffer=i!==void 0?i:new e.constructor(n),this.sampleValues=e,this.valueSize=n,this.settings=null,this.DefaultSettings_={}}evaluate(t){let e=this.parameterPositions,n=this._cachedIndex,i=e[n],s=e[n-1];n:{t:{let r;e:{i:if(!(t<i)){for(let a=n+2;;){if(i===void 0){if(t<s)break i;return n=e.length,this._cachedIndex=n,this.copySampleValue_(n-1)}if(n===a)break;if(s=i,i=e[++n],t<i)break t}r=e.length;break e}if(!(t>=s)){let a=e[1];if(t<a)n=2,s=a;for(let o=n-2;;){if(s===void 0)return this._cachedIndex=0,this.copySampleValue_(0);if(n===o)break;if(i=s,s=e[--n-1],t>=s)break t}r=n,n=0;break e}break n}while(n<r){let a=n+r>>>1;if(t<e[a])r=a;else n=a+1}if(i=e[n],s=e[n-1],s===void 0)return this._cachedIndex=0,this.copySampleValue_(0);if(i===void 0)return n=e.length,this._cachedIndex=n,this.copySampleValue_(n-1)}this._cachedIndex=n,this.intervalChanged_(n,s,i)}return this.interpolate_(n,s,t,i)}getSettings_(){return this.settings||this.DefaultSettings_}copySampleValue_(t){let e=this.resultBuffer,n=this.sampleValues,i=this.valueSize,s=t*i;for(let r=0;r!==i;++r)e[r]=n[s+r];return e}interpolate_(){throw Error("THREE.Interpolant: Call to abstract method.")}intervalChanged_(){}}class Ec extends fs{constructor(t,e,n,i){super(t,e,n,i),this._weightPrev=-0,this._offsetPrev=-0,this._weightNext=-0,this._offsetNext=-0,this.DefaultSettings_={endingStart:2400,endingEnd:2400}}intervalChanged_(t,e,n){let i=this.parameterPositions,s=t-2,r=t+1,a=i[s],o=i[r];if(a===void 0)switch(this.getSettings_().endingStart){case 2401:s=t,a=2*e-n;break;case 2402:s=i.length-2,a=e+i[s]-i[s+1];break;default:s=t,a=n}if(o===void 0)switch(this.getSettings_().endingEnd){case 2401:r=t,o=2*n-e;break;case 2402:r=1,o=n+i[1]-i[0];break;default:r=t-1,o=e}let l=(n-e)*.5,c=this.valueSize;this._weightPrev=l/(e-a),this._weightNext=l/(o-n),this._offsetPrev=s*c,this._offsetNext=r*c}interpolate_(t,e,n,i){let s=this.resultBuffer,r=this.sampleValues,a=this.valueSize,o=t*a,l=o-a,c=this._offsetPrev,u=this._offsetNext,d=this._weightPrev,h=this._weightNext,f=(n-e)/(i-e),g=f*f,S=g*f,p=-d*S+2*d*g-d*f,m=(1+d)*S+(-1.5-2*d)*g+(-.5+d)*f+1,T=(-1-h)*S+(1.5+h)*g+.5*f,w=h*S-h*g;for(let b=0;b!==a;++b)s[b]=p*r[c+b]+m*r[l+b]+T*r[o+b]+w*r[u+b];return s}}class Tc extends fs{constructor(t,e,n,i){super(t,e,n,i)}interpolate_(t,e,n,i){let s=this.resultBuffer,r=this.sampleValues,a=this.valueSize,o=t*a,l=o-a,c=(n-e)/(i-e),u=1-c;for(let d=0;d!==a;++d)s[d]=r[l+d]*u+r[o+d]*c;return s}}class wc extends fs{constructor(t,e,n,i){super(t,e,n,i)}interpolate_(t){return this.copySampleValue_(t-1)}}class Ac extends fs{interpolate_(t,e,n,i){let s=this.resultBuffer,r=this.sampleValues,a=this.valueSize,o=t*a,l=o-a,c=this.inTangents,u=this.outTangents;if(!c||!u){let f=(n-e)/(i-e),g=1-f;for(let S=0;S!==a;++S)s[S]=r[l+S]*g+r[o+S]*f;return s}let d=a*2,h=t-1;for(let f=0;f!==a;++f){let g=r[l+f],S=r[o+f],p=h*d+f*2,m=u[p],T=u[p+1],w=t*d+f*2,b=c[w],C=c[w+1],D=Zp(n,e,m,b,i);s[f]=od(D,g,T,C,S)}return s}}function od(t,e,n,i,s){let r=1-t;return r*r*r*e+3*r*r*t*n+3*r*t*t*i+t*t*t*s}function Yp(t,e,n,i,s){let r=1-t;return 3*r*r*(n-e)+6*r*t*(i-n)+3*t*t*(s-i)}function Zp(t,e,n,i,s){let r=(t-e)/(s-e);for(let a=0;a<8;a++){let o=od(r,e,n,i,s)-t;if(Math.abs(o)<1e-10)break;let l=Yp(r,e,n,i,s);if(Math.abs(l)<1e-10)break;r=Math.max(0,Math.min(1,r-o/l))}return r}class Zn{constructor(t,e,n,i){if(t===void 0)throw Error("THREE.KeyframeTrack: track name is undefined");if(e===void 0||e.length===0)throw Error("THREE.KeyframeTrack: no keyframes in track named "+t);this.name=t,this.times=Ns(e,this.TimeBufferType),this.values=Ns(n,this.ValueBufferType),this.setInterpolation(i||this.DefaultInterpolation)}static toJSON(t){let e=t.constructor,n;if(e.toJSON!==this.toJSON)n=e.toJSON(t);else{n={name:t.name,times:Ns(t.times,Array),values:Ns(t.values,Array)};let i=t.getInterpolation();if(i!==t.DefaultInterpolation)n.interpolation=i;if(Sa(t.settings))n.settings={inTangents:Ns(t.settings.inTangents,Array),outTangents:Ns(t.settings.outTangents,Array)}}return n.type=t.ValueTypeName,n}InterpolantFactoryMethodDiscrete(t){return new wc(this.times,this.values,this.getValueSize(),t)}InterpolantFactoryMethodLinear(t){return new Tc(this.times,this.values,this.getValueSize(),t)}InterpolantFactoryMethodSmooth(t){return new Ec(this.times,this.values,this.getValueSize(),t)}InterpolantFactoryMethodBezier(t){let e=new Ac(this.times,this.values,this.getValueSize(),t);if(this.settings)e.inTangents=this.settings.inTangents,e.outTangents=this.settings.outTangents;return e}setInterpolation(t){let e;switch(t){case 2300:e=this.InterpolantFactoryMethodDiscrete;break;case 2301:e=this.InterpolantFactoryMethodLinear;break;case 2302:e=this.InterpolantFactoryMethodSmooth;break;case 2303:e=this.InterpolantFactoryMethodBezier;break}if(e===void 0){let n="unsupported interpolation for "+this.ValueTypeName+" keyframe track named "+this.name;if(this.createInterpolant===void 0)if(t!==this.DefaultInterpolation)this.setInterpolation(this.DefaultInterpolation);else throw Error(n);return te("KeyframeTrack:",n),this}return this.createInterpolant=e,this}getInterpolation(){switch(this.createInterpolant){case this.InterpolantFactoryMethodDiscrete:return 2300;case this.InterpolantFactoryMethodLinear:return 2301;case this.InterpolantFactoryMethodSmooth:return 2302;case this.InterpolantFactoryMethodBezier:return 2303}}getValueSize(){return this.values.length/this.times.length}shift(t){if(t!==0){let e=this.times;for(let n=0,i=e.length;n!==i;++n)e[n]+=t;if(Sa(this.settings))Zh(this.settings.inTangents,t),Zh(this.settings.outTangents,t)}return this}scale(t){if(t!==1){let e=this.times;for(let n=0,i=e.length;n!==i;++n)e[n]*=t;if(Sa(this.settings))Jh(this.settings.inTangents,t),Jh(this.settings.outTangents,t)}return this}trim(t,e){let n=this.times,i=n.length,s=0,r=i-1;while(s!==i&&n[s]<t)++s;while(r!==-1&&n[r]>e)--r;if(++r,s!==0||r!==i){if(s>=r)r=Math.max(r,1),s=r-1;let a=this.getValueSize();this.times=n.slice(s,r),this.values=this.values.slice(s*a,r*a)}return this}validate(){let t=!0,e=this.getValueSize();if(e-Math.floor(e)!==0)ee("KeyframeTrack: Invalid value size in track.",this),t=!1;let n=this.times,i=this.values,s=n.length;if(s===0)ee("KeyframeTrack: Track is empty.",this),t=!1;let r=null;for(let a=0;a!==s;a++){let o=n[a];if(typeof o==="number"&&isNaN(o)){ee("KeyframeTrack: Time is not a valid number.",this,a,o),t=!1;break}if(r!==null&&r>o){ee("KeyframeTrack: Out of order keys.",this,a,o,r),t=!1;break}r=o}if(i!==void 0){if(Zf(i))for(let a=0,o=i.length;a!==o;++a){let l=i[a];if(isNaN(l)){ee("KeyframeTrack: Value is not a valid number.",this,a,l),t=!1;break}}}return t}optimize(){let t=this.times.slice(),e=this.values.slice(),n=this.getValueSize(),i=this.getInterpolation()===2302,s=t.length-1,r=1;for(let a=1;a<s;++a){let o=!1,l=t[a],c=t[a+1];if(l!==c&&(a!==1||l!==t[0]))if(!i){let u=a*n,d=u-n,h=u+n;for(let f=0;f!==n;++f){let g=e[u+f];if(g!==e[d+f]||g!==e[h+f]){o=!0;break}}}else o=!0;if(o){if(a!==r){t[r]=t[a];let u=a*n,d=r*n;for(let h=0;h!==n;++h)e[d+h]=e[u+h]}++r}}if(s>0){t[r]=t[s];for(let a=s*n,o=r*n,l=0;l!==n;++l)e[o+l]=e[a+l];++r}if(r!==t.length)this.times=t.slice(0,r),this.values=e.slice(0,r*n);else this.times=t,this.values=e;return this}clone(){let t=this.times.slice(),e=this.values.slice(),i=new this.constructor(this.name,t,e);if(i.createInterpolant=this.createInterpolant,Sa(this.settings))i.settings={inTangents:this.settings.inTangents.slice(),outTangents:this.settings.outTangents.slice()};return i}}function Zh(t,e){for(let n=0,i=t.length;n!==i;n+=2)t[n]+=e}function Jh(t,e){for(let n=0,i=t.length;n!==i;n+=2)t[n]*=e}Zn.prototype.ValueTypeName="";Zn.prototype.TimeBufferType=Float32Array;Zn.prototype.ValueBufferType=Float32Array;Zn.prototype.DefaultInterpolation=2301;class ps extends Zn{constructor(t,e,n){super(t,e,n)}}ps.prototype.ValueTypeName="bool";ps.prototype.ValueBufferType=Array;ps.prototype.DefaultInterpolation=2300;ps.prototype.InterpolantFactoryMethodLinear=void 0;ps.prototype.InterpolantFactoryMethodSmooth=void 0;class Rc extends Zn{constructor(t,e,n,i){super(t,e,n,i)}}Rc.prototype.ValueTypeName="color";class Cc extends Zn{constructor(t,e,n,i){super(t,e,n,i)}}Cc.prototype.ValueTypeName="number";class Ic extends fs{constructor(t,e,n,i){super(t,e,n,i)}interpolate_(t,e,n,i){let s=this.resultBuffer,r=this.sampleValues,a=this.valueSize,o=(n-e)/(i-e),l=t*a;for(let c=l+a;l!==c;l+=4)Ke.slerpFlat(s,0,r,l-a,r,l,o);return s}}class to extends Zn{constructor(t,e,n,i){super(t,e,n,i)}InterpolantFactoryMethodLinear(t){return new Ic(this.times,this.values,this.getValueSize(),t)}}to.prototype.ValueTypeName="quaternion";to.prototype.InterpolantFactoryMethodSmooth=void 0;class ms extends Zn{constructor(t,e,n){super(t,e,n)}}ms.prototype.ValueTypeName="string";ms.prototype.ValueBufferType=Array;ms.prototype.DefaultInterpolation=2300;ms.prototype.InterpolantFactoryMethodLinear=void 0;ms.prototype.InterpolantFactoryMethodSmooth=void 0;class Pc extends Zn{constructor(t,e,n,i){super(t,e,n,i)}}Pc.prototype.ValueTypeName="vector";class Lc{constructor(t,e,n){let i=this,s=!1,r=0,a=0,o=void 0,l=[];this.onStart=void 0,this.onLoad=t,this.onProgress=e,this.onError=n,this._abortController=null,this.itemStart=function(c){if(a++,s===!1){if(i.onStart!==void 0)i.onStart(c,r,a)}s=!0},this.itemEnd=function(c){if(r++,i.onProgress!==void 0)i.onProgress(c,r,a);if(r===a){if(s=!1,i.onLoad!==void 0)i.onLoad()}},this.itemError=function(c){if(i.onError!==void 0)i.onError(c)},this.resolveURL=function(c){if(c=c.normalize("NFC"),o)return o(c);return c},this.setURLModifier=function(c){return o=c,this},this.addHandler=function(c,u){return l.push(c,u),this},this.removeHandler=function(c){let u=l.indexOf(c);if(u!==-1)l.splice(u,2);return this},this.getHandler=function(c){for(let u=0,d=l.length;u<d;u+=2){let h=l[u],f=l[u+1];if(h.global)h.lastIndex=0;if(h.test(c))return f}return null},this.abort=function(){return this.abortController.abort(),this._abortController=null,this}}get abortController(){if(!this._abortController)this._abortController=new AbortController;return this._abortController}}var ld=new Lc;class Nc{constructor(t){if(this.manager=t!==void 0?t:ld,this.crossOrigin="anonymous",this.withCredentials=!1,this.path="",this.resourcePath="",this.requestHeader={},this.priority="auto",this.cache="default",typeof __THREE_DEVTOOLS__<"u")__THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe",{detail:this}))}load(){}loadAsync(t,e){let n=this;return new Promise(function(i,s){n.load(t,i,e,s)})}parse(){}setCrossOrigin(t){return this.crossOrigin=t,this}setWithCredentials(t){return this.withCredentials=t,this}setPath(t){return this.path=t,this}setResourcePath(t){return this.resourcePath=t,this}setRequestHeader(t){return this.requestHeader=t,this}setPriority(t){return this.priority=t,this}setCache(t){return this.cache=t,this}abort(){return this}}Nc.DEFAULT_MATERIAL_NAME="__DEFAULT";class eo extends cn{static registerNode(t){this.prototype._lightNode=t}constructor(t,e=1){super(),this.isLight=!0,this.type="Light",this.color=new ae(t),this.intensity=e}copy(t,e){return super.copy(t,e),this.color.copy(t.color),this.intensity=t.intensity,this}toJSON(t){let e=super.toJSON(t);return e.object.color=this.color.getHex(),e.object.intensity=this.intensity,e}}var nl=new Re,$h=new B,Kh=new B;class Dc{constructor(t){this.camera=t,this.intensity=1,this.bias=0,this.biasNode=null,this.normalBias=0,this.radius=1,this.blurSamples=8,this.mapSize=new bt(512,512),this.mapType=1009,this.map=null,this.mapPass=null,this.matrix=new Re,this.autoUpdate=!0,this.needsUpdate=!1,this._frustum=new ns,this._frameExtents=new bt(1,1),this._viewportCount=1,this._viewports=[new Ye(0,0,1,1)]}getViewportCount(){return this._viewportCount}getCamera(){return this.camera}getFrustum(){return this._frustum}updateMatrices(t){let e=this.camera;$h.setFromMatrixPosition(t.matrixWorld),e.position.copy($h),Kh.setFromMatrixPosition(t.target.matrixWorld),e.lookAt(Kh),e.updateMatrixWorld(),this._updateMatrix(e,this.matrix,this._frustum)}_updateMatrix(t,e,n,i){nl.multiplyMatrices(t.projectionMatrix,t.matrixWorldInverse),n.setFromProjectionMatrix(nl,t.coordinateSystem,t.reversedDepth);let s=this._frameExtents,r=i?i.z/s.x:1,a=i?i.w/s.y:1,o=i?i.x/s.x:0,l=i?i.y/s.y:0;if(t.coordinateSystem===2001||t.reversedDepth)e.set(.5*r,0,0,.5*r+o,0,.5*a,0,.5*a+l,0,0,1,0,0,0,0,1);else e.set(.5*r,0,0,.5*r+o,0,.5*a,0,.5*a+l,0,0,.5,.5,0,0,0,1);e.multiply(nl)}getViewport(t){return this._viewports[t]}getFrameExtents(){return this._frameExtents}dispose(){if(this.map)this.map.dispose();if(this.mapPass)this.mapPass.dispose()}copy(t){return this.camera=t.camera.clone(),this.intensity=t.intensity,this.bias=t.bias,this.radius=t.radius,this.autoUpdate=t.autoUpdate,this.needsUpdate=t.needsUpdate,this.normalBias=t.normalBias,this.blurSamples=t.blurSamples,this.mapSize.copy(t.mapSize),this.mapType=t.mapType,this.biasNode=t.biasNode,this}clone(){return new this.constructor().copy(this)}toJSON(){let t={};return t.intensity=this.intensity,t.bias=this.bias,t.normalBias=this.normalBias,t.radius=this.radius,t.blurSamples=this.blurSamples,t.mapSize=this.mapSize.toArray(),t.mapType=this.mapType,t.camera=this.camera.toJSON(!1).object,delete t.camera.matrix,t}}var ba=new B,Ea=new Ke,di=new B;class no extends cn{constructor(){super(),this.isCamera=!0,this.type="Camera",this.matrixWorldInverse=new Re,this.projectionMatrix=new Re,this.projectionMatrixInverse=new Re,this.coordinateSystem=2e3,this._reversedDepth=!1}get reversedDepth(){return this._reversedDepth}copy(t,e){return super.copy(t,e),this.matrixWorldInverse.copy(t.matrixWorldInverse),this.projectionMatrix.copy(t.projectionMatrix),this.projectionMatrixInverse.copy(t.projectionMatrixInverse),this.coordinateSystem=t.coordinateSystem,this}getWorldDirection(t){return super.getWorldDirection(t).negate()}updateMatrixWorld(t){if(super.updateMatrixWorld(t),this.matrixWorld.decompose(ba,Ea,di),di.x===1&&di.y===1&&di.z===1)this.matrixWorldInverse.copy(this.matrixWorld).invert();else this.matrixWorldInverse.compose(ba,Ea,di.set(1,1,1)).invert()}updateWorldMatrix(t,e,n=!1){if(super.updateWorldMatrix(t,e,n),this.matrixWorld.decompose(ba,Ea,di),di.x===1&&di.y===1&&di.z===1)this.matrixWorldInverse.copy(this.matrixWorld).invert();else this.matrixWorldInverse.compose(ba,Ea,di.set(1,1,1)).invert()}clone(){return new this.constructor().copy(this)}}var zi=new B,Qh=new bt,jh=new bt;class Mn extends no{constructor(t=50,e=1,n=.1,i=2e3){super(),this.isPerspectiveCamera=!0,this.type="PerspectiveCamera",this.fov=t,this.zoom=1,this.near=n,this.far=i,this.focus=10,this.aspect=e,this.view=null,this.filmGauge=35,this.filmOffset=0,this.updateProjectionMatrix()}copy(t,e){return super.copy(t,e),this.fov=t.fov,this.zoom=t.zoom,this.near=t.near,this.far=t.far,this.focus=t.focus,this.aspect=t.aspect,this.view=t.view===null?null:Object.assign({},t.view),this.filmGauge=t.filmGauge,this.filmOffset=t.filmOffset,this}setFocalLength(t){let e=.5*this.getFilmHeight()/t;this.fov=Ta*2*Math.atan(e),this.updateProjectionMatrix()}getFocalLength(){let t=Math.tan(Lo*.5*this.fov);return .5*this.getFilmHeight()/t}getEffectiveFOV(){return Ta*2*Math.atan(Math.tan(Lo*.5*this.fov)/this.zoom)}getFilmWidth(){return this.filmGauge*Math.min(this.aspect,1)}getFilmHeight(){return this.filmGauge/Math.max(this.aspect,1)}getViewBounds(t,e,n){zi.set(-1,-1,.5).applyMatrix4(this.projectionMatrixInverse),e.set(zi.x,zi.y).multiplyScalar(-t/zi.z),zi.set(1,1,.5).applyMatrix4(this.projectionMatrixInverse),n.set(zi.x,zi.y).multiplyScalar(-t/zi.z)}getViewSize(t,e){return this.getViewBounds(t,Qh,jh),e.subVectors(jh,Qh)}setViewOffset(t,e,n,i,s,r){if(this.aspect=t/e,this.view===null)this.view={enabled:!0,fullWidth:1,fullHeight:1,offsetX:0,offsetY:0,width:1,height:1};this.view.enabled=!0,this.view.fullWidth=t,this.view.fullHeight=e,this.view.offsetX=n,this.view.offsetY=i,this.view.width=s,this.view.height=r,this.updateProjectionMatrix()}clearViewOffset(){if(this.view!==null)this.view.enabled=!1;this.updateProjectionMatrix()}updateProjectionMatrix(){let t=this.near,e=t*Math.tan(Lo*.5*this.fov)/this.zoom,n=2*e,i=this.aspect*n,s=-.5*i,r=this.view;if(this.view!==null&&this.view.enabled){let{fullWidth:o,fullHeight:l}=r;s+=r.offsetX*i/o,e-=r.offsetY*n/l,i*=r.width/o,n*=r.height/l}let a=this.filmOffset;if(a!==0)s+=t*a/this.getFilmWidth();this.projectionMatrix.makePerspective(s,s+i,e,e-n,t,this.far,this.coordinateSystem,this.reversedDepth),this.projectionMatrixInverse.copy(this.projectionMatrix).invert()}toJSON(t){let e=super.toJSON(t);if(e.object.fov=this.fov,e.object.zoom=this.zoom,e.object.near=this.near,e.object.far=this.far,e.object.focus=this.focus,e.object.aspect=this.aspect,this.view!==null)e.object.view=Object.assign({},this.view);return e.object.filmGauge=this.filmGauge,e.object.filmOffset=this.filmOffset,e}}class cd extends Dc{constructor(){super(new Mn(90,1,.5,500)),this.isPointLightShadow=!0}}class Ks extends eo{constructor(t,e,n=0,i=2){super(t,e),this.isPointLight=!0,this.type="PointLight",this.distance=n,this.decay=i,this.shadow=new cd}get power(){return this.intensity*4*Math.PI}set power(t){this.intensity=t/(4*Math.PI)}dispose(){super.dispose(),this.shadow.dispose()}copy(t,e){return super.copy(t,e),this.distance=t.distance,this.decay=t.decay,this.shadow=t.shadow.clone(),this}toJSON(t){let e=super.toJSON(t);return e.object.distance=this.distance,e.object.decay=this.decay,e.object.shadow=this.shadow.toJSON(),e}}class Uc extends no{constructor(t=-1,e=1,n=1,i=-1,s=.1,r=2e3){super(),this.isOrthographicCamera=!0,this.type="OrthographicCamera",this.zoom=1,this.view=null,this.left=t,this.right=e,this.top=n,this.bottom=i,this.near=s,this.far=r,this.updateProjectionMatrix()}copy(t,e){return super.copy(t,e),this.left=t.left,this.right=t.right,this.top=t.top,this.bottom=t.bottom,this.near=t.near,this.far=t.far,this.zoom=t.zoom,this.view=t.view===null?null:Object.assign({},t.view),this}setViewOffset(t,e,n,i,s,r){if(this.view===null)this.view={enabled:!0,fullWidth:1,fullHeight:1,offsetX:0,offsetY:0,width:1,height:1};this.view.enabled=!0,this.view.fullWidth=t,this.view.fullHeight=e,this.view.offsetX=n,this.view.offsetY=i,this.view.width=s,this.view.height=r,this.updateProjectionMatrix()}clearViewOffset(){if(this.view!==null)this.view.enabled=!1;this.updateProjectionMatrix()}updateProjectionMatrix(){let t=(this.right-this.left)/(2*this.zoom),e=(this.top-this.bottom)/(2*this.zoom),n=(this.right+this.left)/2,i=(this.top+this.bottom)/2,s=n-t,r=n+t,a=i+e,o=i-e;if(this.view!==null&&this.view.enabled){let l=(this.right-this.left)/this.view.fullWidth/this.zoom,c=(this.top-this.bottom)/this.view.fullHeight/this.zoom;s+=l*this.view.offsetX,r=s+l*this.view.width,a-=c*this.view.offsetY,o=a-c*this.view.height}this.projectionMatrix.makeOrthographic(s,r,a,o,this.near,this.far,this.coordinateSystem,this.reversedDepth),this.projectionMatrixInverse.copy(this.projectionMatrix).invert()}toJSON(t){let e=super.toJSON(t);if(e.object.zoom=this.zoom,e.object.left=this.left,e.object.right=this.right,e.object.top=this.top,e.object.bottom=this.bottom,e.object.near=this.near,e.object.far=this.far,this.view!==null)e.object.view=Object.assign({},this.view);return e}}class io extends eo{constructor(t,e){super(t,e),this.isAmbientLight=!0,this.type="AmbientLight"}}var Ds=-90,Us=1;class Or extends cn{constructor(t,e,n){super(),this.type="CubeCamera",this.renderTarget=n,this.coordinateSystem=null,this.activeMipmapLevel=0;let i=new Mn(Ds,Us,t,e);i.layers=this.layers,this.add(i);let s=new Mn(Ds,Us,t,e);s.layers=this.layers,this.add(s);let r=new Mn(Ds,Us,t,e);r.layers=this.layers,this.add(r);let a=new Mn(Ds,Us,t,e);a.layers=this.layers,this.add(a);let o=new Mn(Ds,Us,t,e);o.layers=this.layers,this.add(o);let l=new Mn(Ds,Us,t,e);l.layers=this.layers,this.add(l)}updateCoordinateSystem(){let t=this.coordinateSystem,e=this.children.concat(),[n,i,s,r,a,o]=e;for(let l of e)this.remove(l);if(t===2e3)n.up.set(0,1,0),n.lookAt(1,0,0),i.up.set(0,1,0),i.lookAt(-1,0,0),s.up.set(0,0,-1),s.lookAt(0,1,0),r.up.set(0,0,1),r.lookAt(0,-1,0),a.up.set(0,1,0),a.lookAt(0,0,1),o.up.set(0,1,0),o.lookAt(0,0,-1);else if(t===2001)n.up.set(0,-1,0),n.lookAt(-1,0,0),i.up.set(0,-1,0),i.lookAt(1,0,0),s.up.set(0,0,1),s.lookAt(0,1,0),r.up.set(0,0,-1),r.lookAt(0,-1,0),a.up.set(0,-1,0),a.lookAt(0,0,1),o.up.set(0,-1,0),o.lookAt(0,0,-1);else throw Error("THREE.CubeCamera.updateCoordinateSystem(): Invalid coordinate system: "+t);for(let l of e)this.add(l),l.updateMatrixWorld()}update(t,e){if(this.parent===null)this.updateMatrixWorld();let{renderTarget:n,activeMipmapLevel:i}=this;if(this.coordinateSystem!==t.coordinateSystem)this.coordinateSystem=t.coordinateSystem,this.updateCoordinateSystem();let[s,r,a,o,l,c]=this.children,u=t.getRenderTarget(),d=t.getActiveCubeFace(),h=t.getActiveMipmapLevel(),f=t.xr.enabled;t.xr.enabled=!1;let g=n.texture.mipmapsAutoUpdate;n.texture.mipmapsAutoUpdate=!1;let S=!1;if(t.isWebGLRenderer===!0)S=t.state.buffers.depth.getReversed();else S=t.reversedDepthBuffer;if(t.setRenderTarget(n,0,i),S&&t.autoClear===!1)t.clearDepth();if(t.render(e,s),t.setRenderTarget(n,1,i),S&&t.autoClear===!1)t.clearDepth();if(t.render(e,r),t.setRenderTarget(n,2,i),S&&t.autoClear===!1)t.clearDepth();if(t.render(e,a),t.setRenderTarget(n,3,i),S&&t.autoClear===!1)t.clearDepth();if(t.render(e,o),t.setRenderTarget(n,4,i),S&&t.autoClear===!1)t.clearDepth();if(t.render(e,l),n.texture.mipmapsAutoUpdate=g,t.setRenderTarget(n,5,i),S&&t.autoClear===!1)t.clearDepth();t.render(e,c),t.setRenderTarget(u,d,h),t.xr.enabled=f,n.texture.needsPMREMUpdate=!0}}class Fc extends Mn{constructor(t=[]){super(),this.isArrayCamera=!0,this.isMultiViewCamera=!1,this.cameras=t,this.perCameraFrustumCulled=!1}}var Oc="\\[\\]\\.:\\/",Jp=new RegExp("["+Oc+"]","g"),Bc="[^"+Oc+"]",$p="[^"+Oc.replace("\\.","")+"]",Kp=/((?:WC+[\/:])*)/.source.replace("WC",Bc),Qp=/(WCOD+)?/.source.replace("WCOD",$p),jp=/(?:\.(WC+)(?:\[(.+)\])?)?/.source.replace("WC",Bc),tm=/\.(WC+)(?:\[(.+)\])?/.source.replace("WC",Bc),em=new RegExp("^"+Kp+Qp+jp+tm+"$"),nm=["material","materials","bones","map"];class hd{constructor(t,e,n){let i=n||Ne.parseTrackName(e);this._targetGroup=t,this._bindings=t.subscribe_(e,i)}getValue(t,e){this.bind();let n=this._targetGroup.nCachedObjects_,i=this._bindings[n];if(i!==void 0)i.getValue(t,e)}setValue(t,e){let n=this._bindings;for(let i=this._targetGroup.nCachedObjects_,s=n.length;i!==s;++i)n[i].setValue(t,e)}bind(){let t=this._bindings;for(let e=this._targetGroup.nCachedObjects_,n=t.length;e!==n;++e)t[e].bind()}unbind(){let t=this._bindings;for(let e=this._targetGroup.nCachedObjects_,n=t.length;e!==n;++e)t[e].unbind()}}class Ne{constructor(t,e,n){this.path=e,this.parsedPath=n||Ne.parseTrackName(e),this.node=Ne.findNode(t,this.parsedPath.nodeName),this.rootNode=t,this.getValue=this._getValue_unbound,this.setValue=this._setValue_unbound}static create(t,e,n){if(!(t&&t.isAnimationObjectGroup))return new Ne(t,e,n);else return new Ne.Composite(t,e,n)}static sanitizeNodeName(t){return t.replace(/\s/g,"_").replace(Jp,"")}static parseTrackName(t){let e=em.exec(t);if(e===null)throw Error("THREE.PropertyBinding: Cannot parse trackName: "+t);let n={nodeName:e[2],objectName:e[3],objectIndex:e[4],propertyName:e[5],propertyIndex:e[6]},i=n.nodeName&&n.nodeName.lastIndexOf(".");if(i!==void 0&&i!==-1){let s=n.nodeName.substring(i+1);if(nm.indexOf(s)!==-1)n.nodeName=n.nodeName.substring(0,i),n.objectName=s}if(n.propertyName===null||n.propertyName.length===0)throw Error("THREE.PropertyBinding: can not parse propertyName from trackName: "+t);return n}static findNode(t,e){if(e===void 0||e===""||e==="."||e===-1||e===t.name||e===t.uuid)return t;if(t.skeleton){let n=t.skeleton.getBoneByName(e);if(n!==void 0)return n}if(t.children){let n=function(s){for(let r=0;r<s.length;r++){let a=s[r];if(a.name===e||a.uuid===e)return a;let o=n(a.children);if(o)return o}return null},i=n(t.children);if(i)return i}return null}_getValue_unavailable(){}_setValue_unavailable(){}_getValue_direct(t,e){t[e]=this.targetObject[this.propertyName]}_getValue_array(t,e){let n=this.resolvedProperty;for(let i=0,s=n.length;i!==s;++i)t[e++]=n[i]}_getValue_arrayElement(t,e){t[e]=this.resolvedProperty[this.propertyIndex]}_getValue_toArray(t,e){this.resolvedProperty.toArray(t,e)}_setValue_direct(t,e){this.targetObject[this.propertyName]=t[e]}_setValue_direct_setNeedsUpdate(t,e){this.targetObject[this.propertyName]=t[e],this.targetObject.needsUpdate=!0}_setValue_direct_setMatrixWorldNeedsUpdate(t,e){this.targetObject[this.propertyName]=t[e],this.targetObject.matrixWorldNeedsUpdate=!0}_setValue_array(t,e){let n=this.resolvedProperty;for(let i=0,s=n.length;i!==s;++i)n[i]=t[e++]}_setValue_array_setNeedsUpdate(t,e){let n=this.resolvedProperty;for(let i=0,s=n.length;i!==s;++i)n[i]=t[e++];this.targetObject.needsUpdate=!0}_setValue_array_setMatrixWorldNeedsUpdate(t,e){let n=this.resolvedProperty;for(let i=0,s=n.length;i!==s;++i)n[i]=t[e++];this.targetObject.matrixWorldNeedsUpdate=!0}_setValue_arrayElement(t,e){this.resolvedProperty[this.propertyIndex]=t[e]}_setValue_arrayElement_setNeedsUpdate(t,e){this.resolvedProperty[this.propertyIndex]=t[e],this.targetObject.needsUpdate=!0}_setValue_arrayElement_setMatrixWorldNeedsUpdate(t,e){this.resolvedProperty[this.propertyIndex]=t[e],this.targetObject.matrixWorldNeedsUpdate=!0}_setValue_fromArray(t,e){this.resolvedProperty.fromArray(t,e)}_setValue_fromArray_setNeedsUpdate(t,e){this.resolvedProperty.fromArray(t,e),this.targetObject.needsUpdate=!0}_setValue_fromArray_setMatrixWorldNeedsUpdate(t,e){this.resolvedProperty.fromArray(t,e),this.targetObject.matrixWorldNeedsUpdate=!0}_getValue_unbound(t,e){this.bind(),this.getValue(t,e)}_setValue_unbound(t,e){this.bind(),this.setValue(t,e)}bind(){let t=this.node,e=this.parsedPath,{objectName:n,propertyName:i,propertyIndex:s}=e;if(!t)t=Ne.findNode(this.rootNode,e.nodeName),this.node=t;if(this.getValue=this._getValue_unavailable,this.setValue=this._setValue_unavailable,!t){te("PropertyBinding: No target node found for track: "+this.path+".");return}if(n){let l=e.objectIndex;switch(n){case"materials":if(!t.material){ee("PropertyBinding: Can not bind to material as node does not have a material.",this);return}if(!t.material.materials){ee("PropertyBinding: Can not bind to material.materials as node.material does not have a materials array.",this);return}t=t.material.materials;break;case"bones":if(!t.skeleton){ee("PropertyBinding: Can not bind to bones as node does not have a skeleton.",this);return}t=t.skeleton.bones;for(let c=0;c<t.length;c++)if(t[c].name===l){l=c;break}break;case"map":if("map"in t){t=t.map;break}if(!t.material){ee("PropertyBinding: Can not bind to material as node does not have a material.",this);return}if(!t.material.map){ee("PropertyBinding: Can not bind to material.map as node.material does not have a map.",this);return}t=t.material.map;break;default:if(t[n]===void 0){ee("PropertyBinding: Can not bind to objectName of node undefined.",this);return}t=t[n]}if(l!==void 0){if(t[l]===void 0){ee("PropertyBinding: Trying to bind to objectIndex of objectName, but is undefined.",this,t);return}t=t[l]}}let r=t[i];if(r===void 0){let l=e.nodeName;ee("PropertyBinding: Trying to update property for track: "+l+"."+i+" but it wasn't found.",t);return}let a=this.Versioning.None;if(this.targetObject=t,t.isMaterial===!0)a=this.Versioning.NeedsUpdate;else if(t.isObject3D===!0)a=this.Versioning.MatrixWorldNeedsUpdate;let o=this.BindingType.Direct;if(s!==void 0){if(i==="morphTargetInfluences"){if(!t.geometry){ee("PropertyBinding: Can not bind to morphTargetInfluences because node does not have a geometry.",this);return}if(!t.geometry.morphAttributes){ee("PropertyBinding: Can not bind to morphTargetInfluences because node does not have a geometry.morphAttributes.",this);return}if(t.morphTargetDictionary[s]!==void 0)s=t.morphTargetDictionary[s]}o=this.BindingType.ArrayElement,this.resolvedProperty=r,this.propertyIndex=s}else if(r.fromArray!==void 0&&r.toArray!==void 0)o=this.BindingType.HasFromToArray,this.resolvedProperty=r;else if(Array.isArray(r))o=this.BindingType.EntireArray,this.resolvedProperty=r;else this.propertyName=i;this.getValue=this.GetterByBindingType[o],this.setValue=this.SetterByBindingTypeAndVersioning[o][a]}unbind(){this.node=null,this.getValue=this._getValue_unbound,this.setValue=this._setValue_unbound}}Ne.Composite=hd;Ne.prototype.BindingType={Direct:0,EntireArray:1,ArrayElement:2,HasFromToArray:3};Ne.prototype.Versioning={None:0,NeedsUpdate:1,MatrixWorldNeedsUpdate:2};Ne.prototype.GetterByBindingType=[Ne.prototype._getValue_direct,Ne.prototype._getValue_array,Ne.prototype._getValue_arrayElement,Ne.prototype._getValue_toArray];Ne.prototype.SetterByBindingTypeAndVersioning=[[Ne.prototype._setValue_direct,Ne.prototype._setValue_direct_setNeedsUpdate,Ne.prototype._setValue_direct_setMatrixWorldNeedsUpdate],[Ne.prototype._setValue_array,Ne.prototype._setValue_array_setNeedsUpdate,Ne.prototype._setValue_array_setMatrixWorldNeedsUpdate],[Ne.prototype._setValue_arrayElement,Ne.prototype._setValue_arrayElement_setNeedsUpdate,Ne.prototype._setValue_arrayElement_setMatrixWorldNeedsUpdate],[Ne.prototype._setValue_fromArray,Ne.prototype._setValue_fromArray_setNeedsUpdate,Ne.prototype._setValue_fromArray_setMatrixWorldNeedsUpdate]];var av=new Float32Array(1);var tu=new Re;class so{constructor(t,e,n=0,i=1/0){this.ray=new Cr(t,e),this.near=n,this.far=i,this.camera=null,this.layers=new wr,this.params={Mesh:{},Line:{threshold:1},LOD:{},Points:{threshold:1},Sprite:{}}}set(t,e){this.ray.set(t,e)}setFromCamera(t,e){if(e.isPerspectiveCamera)this.ray.origin.setFromMatrixPosition(e.matrixWorld),this.ray.direction.set(t.x,t.y,.5).unproject(e).sub(this.ray.origin).normalize(),this.camera=e;else if(e.isOrthographicCamera)this.ray.origin.set(t.x,t.y,e.projectionMatrix.elements[14]).unproject(e),this.ray.direction.set(0,0,-1).transformDirection(e.matrixWorld),this.camera=e;else ee("Raycaster: Unsupported camera type: "+e.type)}setFromXRController(t){return tu.identity().extractRotation(t.matrixWorld),this.ray.origin.setFromMatrixPosition(t.matrixWorld),this.ray.direction.set(0,0,-1).applyMatrix4(tu),this}intersectObject(t,e=!0,n=[]){return ol(t,this,n,e),n.sort(eu),n}intersectObjects(t,e=!0,n=[]){for(let i=0,s=t.length;i<s;i++)ol(t[i],this,n,e);return n.sort(eu),n}}function eu(t,e){return t.distance-e.distance}function ol(t,e,n,i){let s=!0;if(t.layers.test(e.layers)){if(t.raycast(e,n)===!1)s=!1}if(s===!0&&i===!0){let r=t.children;for(let a=0,o=r.length;a<o;a++)ol(r[a],e,n,!0)}}class ud{static{this.prototype.isMatrix2=!0}constructor(t,e,n,i){if(this.elements=[1,0,0,1],t!==void 0)this.set(t,e,n,i)}identity(){return this.set(1,0,0,1),this}fromArray(t,e=0){for(let n=0;n<4;n++)this.elements[n]=t[n+e];return this}set(t,e,n,i){let s=this.elements;return s[0]=t,s[2]=e,s[1]=n,s[3]=i,this}}function zc(t,e,n,i){let s=im(i);switch(n){case 1021:return t*e;case 1028:return t*e/s.components*s.byteLength;case 1029:return t*e/s.components*s.byteLength;case 1030:return t*e*2/s.components*s.byteLength;case 1031:return t*e*2/s.components*s.byteLength;case 1022:return t*e*3/s.components*s.byteLength;case 1023:return t*e*4/s.components*s.byteLength;case 1033:return t*e*4/s.components*s.byteLength;case 33776:case 33777:return Math.floor((t+3)/4)*Math.floor((e+3)/4)*8;case 33778:case 33779:return Math.floor((t+3)/4)*Math.floor((e+3)/4)*16;case 35841:case 35843:return Math.max(t,16)*Math.max(e,8)/4;case 35840:case 35842:return Math.max(t,8)*Math.max(e,8)/2;case 36196:case 37492:case 37488:case 37489:return Math.floor((t+3)/4)*Math.floor((e+3)/4)*8;case 37496:case 37490:case 37491:return Math.floor((t+3)/4)*Math.floor((e+3)/4)*16;case 37808:return Math.floor((t+3)/4)*Math.floor((e+3)/4)*16;case 37809:return Math.floor((t+4)/5)*Math.floor((e+3)/4)*16;case 37810:return Math.floor((t+4)/5)*Math.floor((e+4)/5)*16;case 37811:return Math.floor((t+5)/6)*Math.floor((e+4)/5)*16;case 37812:return Math.floor((t+5)/6)*Math.floor((e+5)/6)*16;case 37813:return Math.floor((t+7)/8)*Math.floor((e+4)/5)*16;case 37814:return Math.floor((t+7)/8)*Math.floor((e+5)/6)*16;case 37815:return Math.floor((t+7)/8)*Math.floor((e+7)/8)*16;case 37816:return Math.floor((t+9)/10)*Math.floor((e+4)/5)*16;case 37817:return Math.floor((t+9)/10)*Math.floor((e+5)/6)*16;case 37818:return Math.floor((t+9)/10)*Math.floor((e+7)/8)*16;case 37819:return Math.floor((t+9)/10)*Math.floor((e+9)/10)*16;case 37820:return Math.floor((t+11)/12)*Math.floor((e+9)/10)*16;case 37821:return Math.floor((t+11)/12)*Math.floor((e+11)/12)*16;case 36492:case 36494:case 36495:return Math.ceil(t/4)*Math.ceil(e/4)*16;case 36283:case 36284:return Math.ceil(t/4)*Math.ceil(e/4)*8;case 36285:case 36286:return Math.ceil(t/4)*Math.ceil(e/4)*16}throw Error(`Unable to determine texture byte length for ${n} format.`)}function im(t){switch(t){case 1009:case 1010:return{byteLength:1,components:1};case 1012:case 1011:case 1016:return{byteLength:2,components:1};case 1017:case 1018:return{byteLength:2,components:4};case 1014:case 1013:case 1015:return{byteLength:4,components:1};case 35902:case 35899:return{byteLength:4,components:3}}throw Error(`THREE.TextureUtils: Unknown texture type ${t}.`)}if(typeof __THREE_DEVTOOLS__<"u")__THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("register",{detail:{revision:"187"}}));if(typeof window<"u")if(window.__THREE__)te("WARNING: Multiple instances of Three.js being imported.");else window.__THREE__="187";function Nd(){let t=null,e=!1,n=null,i=null;function s(r,a){i=t.requestAnimationFrame(s),n(r,a)}return{start:function(){if(e===!0)return;if(n===null)return;if(t===null)return;i=t.requestAnimationFrame(s),e=!0},stop:function(){if(t!==null)t.cancelAnimationFrame(i);e=!1},setAnimationLoop:function(r){n=r},setContext:function(r){t=r}}}function hm(t){let e=new WeakMap;function n(o,l){let{array:c,usage:u}=o,d=c.byteLength,h=t.createBuffer();t.bindBuffer(l,h),t.bufferData(l,c,u),o.onUploadCallback();let f;if(c instanceof Float32Array)f=t.FLOAT;else if(typeof Float16Array<"u"&&c instanceof Float16Array)f=t.HALF_FLOAT;else if(c instanceof Uint16Array)if(o.isFloat16BufferAttribute)f=t.HALF_FLOAT;else f=t.UNSIGNED_SHORT;else if(c instanceof Int16Array)f=t.SHORT;else if(c instanceof Uint32Array)f=t.UNSIGNED_INT;else if(c instanceof Int32Array)f=t.INT;else if(c instanceof Int8Array)f=t.BYTE;else if(c instanceof Uint8Array)f=t.UNSIGNED_BYTE;else if(c instanceof Uint8ClampedArray)f=t.UNSIGNED_BYTE;else throw Error("THREE.WebGLAttributes: Unsupported buffer data format: "+c);return{buffer:h,type:f,bytesPerElement:c.BYTES_PER_ELEMENT,version:o.version,size:d}}function i(o,l,c){let{array:u,updateRanges:d}=l;if(t.bindBuffer(c,o),d.length===0)t.bufferSubData(c,0,u);else{d.sort((f,g)=>f.start-g.start);let h=0;for(let f=1;f<d.length;f++){let g=d[h],S=d[f];if(S.start<=g.start+g.count+1)g.count=Math.max(g.count,S.start+S.count-g.start);else++h,d[h]=S}d.length=h+1;for(let f=0,g=d.length;f<g;f++){let S=d[f];t.bufferSubData(c,S.start*u.BYTES_PER_ELEMENT,u,S.start,S.count)}l.clearUpdateRanges()}l.onUploadCallback()}function s(o){if(o.isInterleavedBufferAttribute)o=o.data;return e.get(o)}function r(o){if(o.isInterleavedBufferAttribute)o=o.data;let l=e.get(o);if(l)t.deleteBuffer(l.buffer),e.delete(o)}function a(o,l){if(o.isInterleavedBufferAttribute)o=o.data;if(o.isGLBufferAttribute){let u=e.get(o);if(!u||u.version<o.version)e.set(o,{buffer:o.buffer,type:o.type,bytesPerElement:o.elementSize,version:o.version});return}let c=e.get(o);if(c===void 0)e.set(o,n(o,l));else if(c.version<o.version){if(c.size!==o.array.byteLength)throw Error("THREE.WebGLAttributes: The size of the buffer attribute's array buffer does not match the original size. Resizing buffer attributes is not supported.");i(c.buffer,o,l),c.version=o.version}}return{get:s,remove:r,update:a}}var um=`#ifdef USE_ALPHAHASH
	if ( diffuseColor.a < getAlphaHashThreshold( vPosition ) ) discard;
#endif`,dm=`#ifdef USE_ALPHAHASH
	const float ALPHA_HASH_SCALE = 0.05;
	float hash2D( vec2 value ) {
		return fract( 1.0e4 * sin( 17.0 * value.x + 0.1 * value.y ) * ( 0.1 + abs( sin( 13.0 * value.y + value.x ) ) ) );
	}
	float hash3D( vec3 value ) {
		return hash2D( vec2( hash2D( value.xy ), value.z ) );
	}
	float getAlphaHashThreshold( vec3 position ) {
		float maxDeriv = max(
			length( dFdx( position.xyz ) ),
			length( dFdy( position.xyz ) )
		);
		float pixScale = 1.0 / ( ALPHA_HASH_SCALE * maxDeriv );
		vec2 pixScales = vec2(
			exp2( floor( log2( pixScale ) ) ),
			exp2( ceil( log2( pixScale ) ) )
		);
		vec2 alpha = vec2(
			hash3D( floor( pixScales.x * position.xyz ) ),
			hash3D( floor( pixScales.y * position.xyz ) )
		);
		float lerpFactor = fract( log2( pixScale ) );
		float x = ( 1.0 - lerpFactor ) * alpha.x + lerpFactor * alpha.y;
		float a = min( lerpFactor, 1.0 - lerpFactor );
		vec3 cases = vec3(
			x * x / ( 2.0 * a * ( 1.0 - a ) ),
			( x - 0.5 * a ) / ( 1.0 - a ),
			1.0 - ( ( 1.0 - x ) * ( 1.0 - x ) / ( 2.0 * a * ( 1.0 - a ) ) )
		);
		float threshold = ( x < ( 1.0 - a ) )
			? ( ( x < a ) ? cases.x : cases.y )
			: cases.z;
		return clamp( threshold , 1.0e-6, 1.0 );
	}
#endif`,fm=`#ifdef USE_ALPHAMAP
	diffuseColor.a *= texture2D( alphaMap, vAlphaMapUv ).g;
#endif`,pm=`#ifdef USE_ALPHAMAP
	uniform sampler2D alphaMap;
#endif`,mm=`#ifdef USE_ALPHATEST
	#ifdef ALPHA_TO_COVERAGE
	diffuseColor.a = smoothstep( alphaTest, alphaTest + fwidth( diffuseColor.a ), diffuseColor.a );
	if ( diffuseColor.a == 0.0 ) discard;
	#else
	if ( diffuseColor.a < alphaTest ) discard;
	#endif
#endif`,gm=`#ifdef USE_ALPHATEST
	uniform float alphaTest;
#endif`,_m=`#ifdef USE_AOMAP
	float ambientOcclusion = ( texture2D( aoMap, vAoMapUv ).r - 1.0 ) * aoMapIntensity + 1.0;
	reflectedLight.indirectDiffuse *= ambientOcclusion;
	#if defined( USE_CLEARCOAT ) 
		clearcoatSpecularIndirect *= ambientOcclusion;
	#endif
	#if defined( USE_SHEEN ) 
		sheenSpecularIndirect *= ambientOcclusion;
	#endif
	#if defined( USE_ENVMAP ) && defined( STANDARD )
		float dotNV = saturate( dot( geometryNormal, geometryViewDir ) );
		reflectedLight.indirectSpecular *= computeSpecularOcclusion( dotNV, ambientOcclusion, material.roughness );
	#endif
#endif`,xm=`#ifdef USE_AOMAP
	uniform sampler2D aoMap;
	uniform float aoMapIntensity;
#endif`,vm=`#ifdef USE_BATCHING
	#if ! defined( GL_ANGLE_multi_draw )
	#define gl_DrawID _gl_DrawID
	uniform int _gl_DrawID;
	#endif
	uniform highp sampler2D batchingTexture;
	uniform highp usampler2D batchingIdTexture;
	mat4 getBatchingMatrix( const in float i ) {
		int size = textureSize( batchingTexture, 0 ).x;
		int j = int( i ) * 4;
		int x = j % size;
		int y = j / size;
		vec4 v1 = texelFetch( batchingTexture, ivec2( x, y ), 0 );
		vec4 v2 = texelFetch( batchingTexture, ivec2( x + 1, y ), 0 );
		vec4 v3 = texelFetch( batchingTexture, ivec2( x + 2, y ), 0 );
		vec4 v4 = texelFetch( batchingTexture, ivec2( x + 3, y ), 0 );
		return mat4( v1, v2, v3, v4 );
	}
	float getIndirectIndex( const in int i ) {
		int size = textureSize( batchingIdTexture, 0 ).x;
		int x = i % size;
		int y = i / size;
		return float( texelFetch( batchingIdTexture, ivec2( x, y ), 0 ).r );
	}
#endif
#ifdef USE_BATCHING_COLOR
	uniform sampler2D batchingColorTexture;
	vec4 getBatchingColor( const in float i ) {
		int size = textureSize( batchingColorTexture, 0 ).x;
		int j = int( i );
		int x = j % size;
		int y = j / size;
		return texelFetch( batchingColorTexture, ivec2( x, y ), 0 );
	}
#endif`,ym=`#ifdef USE_BATCHING
	mat4 batchingMatrix = getBatchingMatrix( getIndirectIndex( gl_DrawID ) );
#endif`,Mm=`vec3 transformed = vec3( position );
#ifdef USE_ALPHAHASH
	vPosition = vec3( position );
#endif`,Sm=`vec3 objectNormal = vec3( normal );
#ifdef USE_TANGENT
	vec3 objectTangent = vec3( tangent.xyz );
#endif`,bm=`float G_BlinnPhong_Implicit( ) {
	return 0.25;
}
float D_BlinnPhong( const in float shininess, const in float dotNH ) {
	return RECIPROCAL_PI * ( shininess * 0.5 + 1.0 ) * pow( dotNH, shininess );
}
vec3 BRDF_BlinnPhong( const in vec3 lightDir, const in vec3 viewDir, const in vec3 normal, const in vec3 specularColor, const in float shininess ) {
	vec3 halfDir = normalize( lightDir + viewDir );
	float dotNH = saturate( dot( normal, halfDir ) );
	float dotVH = saturate( dot( viewDir, halfDir ) );
	vec3 F = F_Schlick( specularColor, 1.0, dotVH );
	float G = G_BlinnPhong_Implicit( );
	float D = D_BlinnPhong( shininess, dotNH );
	return F * ( G * D );
} // validated`,Em=`#ifdef USE_IRIDESCENCE
	const mat3 XYZ_TO_REC709 = mat3(
		 3.2404542, -0.9692660,  0.0556434,
		-1.5371385,  1.8760108, -0.2040259,
		-0.4985314,  0.0415560,  1.0572252
	);
	vec3 Fresnel0ToIor( vec3 fresnel0 ) {
		vec3 sqrtF0 = sqrt( fresnel0 );
		return ( vec3( 1.0 ) + sqrtF0 ) / ( vec3( 1.0 ) - sqrtF0 );
	}
	vec3 IorToFresnel0( vec3 transmittedIor, float incidentIor ) {
		return pow2( ( transmittedIor - vec3( incidentIor ) ) / ( transmittedIor + vec3( incidentIor ) ) );
	}
	float IorToFresnel0( float transmittedIor, float incidentIor ) {
		return pow2( ( transmittedIor - incidentIor ) / ( transmittedIor + incidentIor ));
	}
	vec3 evalSensitivity( float OPD, vec3 shift ) {
		float phase = 2.0 * PI * OPD * 1.0e-9;
		vec3 val = vec3( 5.4856e-13, 4.4201e-13, 5.2481e-13 );
		vec3 pos = vec3( 1.6810e+06, 1.7953e+06, 2.2084e+06 );
		vec3 var = vec3( 4.3278e+09, 9.3046e+09, 6.6121e+09 );
		vec3 xyz = val * sqrt( 2.0 * PI * var ) * cos( pos * phase + shift ) * exp( - pow2( phase ) * var );
		xyz.x += 9.7470e-14 * sqrt( 2.0 * PI * 4.5282e+09 ) * cos( 2.2399e+06 * phase + shift[ 0 ] ) * exp( - 4.5282e+09 * pow2( phase ) );
		xyz /= 1.0685e-7;
		vec3 rgb = XYZ_TO_REC709 * xyz;
		return rgb;
	}
	vec3 evalIridescence( float outsideIOR, float eta2, float cosTheta1, float thinFilmThickness, vec3 baseF0 ) {
		vec3 I;
		float iridescenceIOR = mix( outsideIOR, eta2, smoothstep( 0.0, 0.03, thinFilmThickness ) );
		float sinTheta2Sq = pow2( outsideIOR / iridescenceIOR ) * ( 1.0 - pow2( cosTheta1 ) );
		float cosTheta2Sq = 1.0 - sinTheta2Sq;
		if ( cosTheta2Sq < 0.0 ) {
			return vec3( 1.0 );
		}
		float cosTheta2 = sqrt( cosTheta2Sq );
		float R0 = IorToFresnel0( iridescenceIOR, outsideIOR );
		float R12 = F_Schlick( R0, 1.0, cosTheta1 );
		float T121 = 1.0 - R12;
		float phi12 = 0.0;
		if ( iridescenceIOR < outsideIOR ) phi12 = PI;
		float phi21 = PI - phi12;
		vec3 baseIOR = Fresnel0ToIor( clamp( baseF0, 0.0, 0.9999 ) );		vec3 R1 = IorToFresnel0( baseIOR, iridescenceIOR );
		vec3 R23 = F_Schlick( R1, 1.0, cosTheta2 );
		vec3 phi23 = vec3( 0.0 );
		if ( baseIOR[ 0 ] < iridescenceIOR ) phi23[ 0 ] = PI;
		if ( baseIOR[ 1 ] < iridescenceIOR ) phi23[ 1 ] = PI;
		if ( baseIOR[ 2 ] < iridescenceIOR ) phi23[ 2 ] = PI;
		float OPD = 2.0 * iridescenceIOR * thinFilmThickness * cosTheta2;
		vec3 phi = vec3( phi21 ) + phi23;
		vec3 R123 = clamp( R12 * R23, 1e-5, 0.9999 );
		vec3 r123 = sqrt( R123 );
		vec3 Rs = pow2( T121 ) * R23 / ( vec3( 1.0 ) - R123 );
		vec3 C0 = R12 + Rs;
		I = C0;
		vec3 Cm = Rs - T121;
		for ( int m = 1; m <= 2; ++ m ) {
			Cm *= r123;
			vec3 Sm = 2.0 * evalSensitivity( float( m ) * OPD, float( m ) * phi );
			I += Cm * Sm;
		}
		return max( I, vec3( 0.0 ) );
	}
#endif`,Tm=`#ifdef USE_BUMPMAP
	uniform sampler2D bumpMap;
	uniform float bumpScale;
	vec2 dHdxy_fwd() {
		vec2 dSTdx = dFdx( vBumpMapUv );
		vec2 dSTdy = dFdy( vBumpMapUv );
		float Hll = bumpScale * texture2D( bumpMap, vBumpMapUv ).x;
		float dBx = bumpScale * texture2D( bumpMap, vBumpMapUv + dSTdx ).x - Hll;
		float dBy = bumpScale * texture2D( bumpMap, vBumpMapUv + dSTdy ).x - Hll;
		return vec2( dBx, dBy );
	}
	vec3 perturbNormalArb( vec3 surf_pos, vec3 surf_norm, vec2 dHdxy, float faceDirection ) {
		vec3 vSigmaX = normalize( dFdx( surf_pos.xyz ) );
		vec3 vSigmaY = normalize( dFdy( surf_pos.xyz ) );
		vec3 vN = surf_norm;
		vec3 R1 = cross( vSigmaY, vN );
		vec3 R2 = cross( vN, vSigmaX );
		float fDet = dot( vSigmaX, R1 ) * faceDirection;
		vec3 vGrad = sign( fDet ) * ( dHdxy.x * R1 + dHdxy.y * R2 );
		return normalize( abs( fDet ) * surf_norm - vGrad );
	}
#endif`,wm=`#if NUM_CLIPPING_PLANES > 0
	vec4 plane;
	#ifdef ALPHA_TO_COVERAGE
		float distanceToPlane, distanceGradient;
		float clipOpacity = 1.0;
		#pragma unroll_loop_start
		for ( int i = 0; i < UNION_CLIPPING_PLANES; i ++ ) {
			plane = clippingPlanes[ i ];
			distanceToPlane = - dot( vClipPosition, plane.xyz ) + plane.w;
			distanceGradient = fwidth( distanceToPlane ) / 2.0;
			clipOpacity *= smoothstep( - distanceGradient, distanceGradient, distanceToPlane );
			if ( clipOpacity == 0.0 ) discard;
		}
		#pragma unroll_loop_end
		#if UNION_CLIPPING_PLANES < NUM_CLIPPING_PLANES
			float unionClipOpacity = 1.0;
			#pragma unroll_loop_start
			for ( int i = UNION_CLIPPING_PLANES; i < NUM_CLIPPING_PLANES; i ++ ) {
				plane = clippingPlanes[ i ];
				distanceToPlane = - dot( vClipPosition, plane.xyz ) + plane.w;
				distanceGradient = fwidth( distanceToPlane ) / 2.0;
				unionClipOpacity *= 1.0 - smoothstep( - distanceGradient, distanceGradient, distanceToPlane );
			}
			#pragma unroll_loop_end
			clipOpacity *= 1.0 - unionClipOpacity;
		#endif
		diffuseColor.a *= clipOpacity;
		if ( diffuseColor.a == 0.0 ) discard;
	#else
		#pragma unroll_loop_start
		for ( int i = 0; i < UNION_CLIPPING_PLANES; i ++ ) {
			plane = clippingPlanes[ i ];
			if ( dot( vClipPosition, plane.xyz ) > plane.w ) discard;
		}
		#pragma unroll_loop_end
		#if UNION_CLIPPING_PLANES < NUM_CLIPPING_PLANES
			bool clipped = true;
			#pragma unroll_loop_start
			for ( int i = UNION_CLIPPING_PLANES; i < NUM_CLIPPING_PLANES; i ++ ) {
				plane = clippingPlanes[ i ];
				clipped = ( dot( vClipPosition, plane.xyz ) > plane.w ) && clipped;
			}
			#pragma unroll_loop_end
			if ( clipped ) discard;
		#endif
	#endif
#endif`,Am=`#if NUM_CLIPPING_PLANES > 0
	varying vec3 vClipPosition;
	uniform vec4 clippingPlanes[ NUM_CLIPPING_PLANES ];
#endif`,Rm=`#if NUM_CLIPPING_PLANES > 0
	varying vec3 vClipPosition;
#endif`,Cm=`#if NUM_CLIPPING_PLANES > 0
	vClipPosition = - mvPosition.xyz;
#endif`,Im=`#if defined( USE_COLOR ) || defined( USE_COLOR_ALPHA )
	diffuseColor *= vColor;
#endif`,Pm=`#if defined( USE_COLOR ) || defined( USE_COLOR_ALPHA )
	varying vec4 vColor;
#endif`,Lm=`#if defined( USE_COLOR ) || defined( USE_COLOR_ALPHA ) || defined( USE_INSTANCING_COLOR ) || defined( USE_BATCHING_COLOR )
	varying vec4 vColor;
#endif`,Nm=`#if defined( USE_COLOR ) || defined( USE_COLOR_ALPHA ) || defined( USE_INSTANCING_COLOR ) || defined( USE_BATCHING_COLOR )
	vColor = vec4( 1.0 );
#endif
#ifdef USE_COLOR_ALPHA
	vColor *= color;
#elif defined( USE_COLOR )
	vColor.rgb *= color;
#endif
#ifdef USE_INSTANCING_COLOR
	vColor.rgb *= instanceColor.rgb;
#endif
#ifdef USE_BATCHING_COLOR
	vColor *= getBatchingColor( getIndirectIndex( gl_DrawID ) );
#endif`,Dm=`#define PI 3.141592653589793
#define PI2 6.283185307179586
#define PI_HALF 1.5707963267948966
#define RECIPROCAL_PI 0.3183098861837907
#define RECIPROCAL_PI2 0.15915494309189535
#define EPSILON 1e-6
#ifndef saturate
#define saturate( a ) clamp( a, 0.0, 1.0 )
#endif
#define whiteComplement( a ) ( 1.0 - saturate( a ) )
float pow2( const in float x ) { return x*x; }
vec3 pow2( const in vec3 x ) { return x*x; }
float pow3( const in float x ) { return x*x*x; }
float pow4( const in float x ) { float x2 = x*x; return x2*x2; }
float max3( const in vec3 v ) { return max( max( v.x, v.y ), v.z ); }
float average( const in vec3 v ) { return dot( v, vec3( 0.3333333 ) ); }
highp float rand( const in vec2 uv ) {
	const highp float a = 12.9898, b = 78.233, c = 43758.5453;
	highp float dt = dot( uv.xy, vec2( a,b ) ), sn = mod( dt, PI );
	return fract( sin( sn ) * c );
}
#ifdef HIGH_PRECISION
	float precisionSafeLength( vec3 v ) { return length( v ); }
#else
	float precisionSafeLength( vec3 v ) {
		float maxComponent = max3( abs( v ) );
		return length( v / maxComponent ) * maxComponent;
	}
#endif
struct IncidentLight {
	vec3 color;
	vec3 direction;
	bool visible;
};
struct ReflectedLight {
	vec3 directDiffuse;
	vec3 directSpecular;
	vec3 indirectDiffuse;
	vec3 indirectSpecular;
};
#ifdef USE_ALPHAHASH
	varying vec3 vPosition;
#endif
vec3 transformDirection( in vec3 dir, in mat4 matrix ) {
	return normalize( ( matrix * vec4( dir, 0.0 ) ).xyz );
}
#define inverseTransformDirection transformDirectionByInverseViewMatrix
vec3 transformNormalByInverseViewMatrix( in vec3 normal, in mat4 viewMatrix ) {
	return normalize( ( vec4( normal, 0.0 ) * viewMatrix ).xyz );
}
vec3 transformDirectionByInverseViewMatrix( in vec3 dir, in mat4 viewMatrix ) {
	return normalize( ( vec4( dir, 0.0 ) * viewMatrix ).xyz );
}
bool isPerspectiveMatrix( mat4 m ) {
	return m[ 2 ][ 3 ] == - 1.0;
}
vec2 equirectUv( in vec3 dir ) {
	float u = atan( dir.z, dir.x ) * RECIPROCAL_PI2 + 0.5;
	float v = asin( clamp( dir.y, - 1.0, 1.0 ) ) * RECIPROCAL_PI + 0.5;
	return vec2( u, v );
}
vec3 BRDF_Lambert( const in vec3 diffuseColor ) {
	return RECIPROCAL_PI * diffuseColor;
}
vec3 F_Schlick( const in vec3 f0, const in float f90, const in float dotVH ) {
	float fresnel = exp2( ( - 5.55473 * dotVH - 6.98316 ) * dotVH );
	return f0 * ( 1.0 - fresnel ) + ( f90 * fresnel );
}
float F_Schlick( const in float f0, const in float f90, const in float dotVH ) {
	float fresnel = exp2( ( - 5.55473 * dotVH - 6.98316 ) * dotVH );
	return f0 * ( 1.0 - fresnel ) + ( f90 * fresnel );
} // validated`,Um=`vec3 transformedNormal = objectNormal;
#ifdef USE_TANGENT
	vec3 transformedTangent = objectTangent;
#endif
#ifdef USE_BATCHING
	mat3 bm = mat3( batchingMatrix );
	transformedNormal /= vec3( dot( bm[ 0 ], bm[ 0 ] ), dot( bm[ 1 ], bm[ 1 ] ), dot( bm[ 2 ], bm[ 2 ] ) );
	transformedNormal = bm * transformedNormal;
	#ifdef USE_TANGENT
		transformedTangent = bm * transformedTangent;
	#endif
#endif
#ifdef USE_INSTANCING
	mat3 im = mat3( instanceMatrix );
	transformedNormal /= vec3( dot( im[ 0 ], im[ 0 ] ), dot( im[ 1 ], im[ 1 ] ), dot( im[ 2 ], im[ 2 ] ) );
	transformedNormal = im * transformedNormal;
	#ifdef USE_TANGENT
		transformedTangent = im * transformedTangent;
	#endif
#endif
transformedNormal = normalMatrix * transformedNormal;
#ifdef FLIP_SIDED
	transformedNormal = - transformedNormal;
#endif
#ifdef USE_TANGENT
	transformedTangent = ( modelViewMatrix * vec4( transformedTangent, 0.0 ) ).xyz;
#endif`,Fm=`#ifdef USE_DISPLACEMENTMAP
	uniform sampler2D displacementMap;
	uniform float displacementScale;
	uniform float displacementBias;
#endif`,Om=`#ifdef USE_DISPLACEMENTMAP
	transformed += normalize( objectNormal ) * ( texture2D( displacementMap, vDisplacementMapUv ).x * displacementScale + displacementBias );
#endif`,Bm=`#ifdef USE_EMISSIVEMAP
	vec4 emissiveColor = texture2D( emissiveMap, vEmissiveMapUv );
	#ifdef DECODE_VIDEO_TEXTURE_EMISSIVE
		emissiveColor = sRGBTransferEOTF( emissiveColor );
	#endif
	totalEmissiveRadiance *= emissiveColor.rgb;
#endif`,zm=`#ifdef USE_EMISSIVEMAP
	uniform sampler2D emissiveMap;
#endif`,km="gl_FragColor = linearToOutputTexel( gl_FragColor );",Gm=`vec4 LinearTransferOETF( in vec4 value ) {
	return value;
}
vec4 sRGBTransferEOTF( in vec4 value ) {
	return vec4( mix( pow( value.rgb * 0.9478672986 + vec3( 0.0521327014 ), vec3( 2.4 ) ), value.rgb * 0.0773993808, vec3( lessThanEqual( value.rgb, vec3( 0.04045 ) ) ) ), value.a );
}
vec4 sRGBTransferOETF( in vec4 value ) {
	return vec4( mix( pow( value.rgb, vec3( 0.41666 ) ) * 1.055 - vec3( 0.055 ), value.rgb * 12.92, vec3( lessThanEqual( value.rgb, vec3( 0.0031308 ) ) ) ), value.a );
}`,Hm=`#ifdef USE_ENVMAP
	#ifdef ENV_WORLDPOS
		vec3 cameraToFrag;
		if ( isOrthographic ) {
			cameraToFrag = normalize( vec3( - viewMatrix[ 0 ][ 2 ], - viewMatrix[ 1 ][ 2 ], - viewMatrix[ 2 ][ 2 ] ) );
		} else {
			cameraToFrag = normalize( vWorldPosition - cameraPosition );
		}
		vec3 worldNormal = transformNormalByInverseViewMatrix( normal, viewMatrix );
		#ifdef ENVMAP_MODE_REFLECTION
			vec3 reflectVec = reflect( cameraToFrag, worldNormal );
		#else
			vec3 reflectVec = refract( cameraToFrag, worldNormal, refractionRatio );
		#endif
	#else
		vec3 reflectVec = vReflect;
	#endif
	#ifdef ENVMAP_TYPE_CUBE
		vec4 envColor = textureCube( envMap, envMapRotation * reflectVec );
		#ifdef ENVMAP_BLENDING_MULTIPLY
			outgoingLight = mix( outgoingLight, outgoingLight * envColor.xyz, specularStrength * reflectivity );
		#elif defined( ENVMAP_BLENDING_MIX )
			outgoingLight = mix( outgoingLight, envColor.xyz, specularStrength * reflectivity );
		#elif defined( ENVMAP_BLENDING_ADD )
			outgoingLight += envColor.xyz * specularStrength * reflectivity;
		#endif
	#endif
#endif`,Vm=`#ifdef USE_ENVMAP
	uniform float envMapIntensity;
	uniform mat3 envMapRotation;
	uniform samplerCube envMap;
	#ifdef ENVMAP_TYPE_PMREM
		float roughnessToMip( const in float roughness ) {
			float r = clamp( roughness, 0.0, 1.0 );
			return ENVMAP_MAX_LOD * r * ( 2.0 - r );
		}
	#endif
#endif`,Wm=`#ifdef USE_ENVMAP
	uniform float reflectivity;
	#if defined( USE_BUMPMAP ) || defined( USE_NORMALMAP ) || defined( PHONG ) || defined( LAMBERT )
		#define ENV_WORLDPOS
	#endif
	#ifdef ENV_WORLDPOS
		varying vec3 vWorldPosition;
		uniform float refractionRatio;
	#else
		varying vec3 vReflect;
	#endif
#endif`,Xm=`#ifdef USE_ENVMAP
	#if defined( USE_BUMPMAP ) || defined( USE_NORMALMAP ) || defined( PHONG ) || defined( LAMBERT )
		#define ENV_WORLDPOS
	#endif
	#ifdef ENV_WORLDPOS
		
		varying vec3 vWorldPosition;
	#else
		varying vec3 vReflect;
		uniform float refractionRatio;
	#endif
#endif`,qm=`#ifdef USE_ENVMAP
	#ifdef ENV_WORLDPOS
		vWorldPosition = worldPosition.xyz;
	#else
		vec3 cameraToVertex;
		if ( isOrthographic ) {
			cameraToVertex = normalize( vec3( - viewMatrix[ 0 ][ 2 ], - viewMatrix[ 1 ][ 2 ], - viewMatrix[ 2 ][ 2 ] ) );
		} else {
			cameraToVertex = normalize( worldPosition.xyz - cameraPosition );
		}
		vec3 worldNormal = transformNormalByInverseViewMatrix( transformedNormal, viewMatrix );
		#ifdef ENVMAP_MODE_REFLECTION
			vReflect = reflect( cameraToVertex, worldNormal );
		#else
			vReflect = refract( cameraToVertex, worldNormal, refractionRatio );
		#endif
	#endif
#endif`,Ym=`#ifdef USE_FOG
	vFogDepth = - mvPosition.z;
#endif`,Zm=`#ifdef USE_FOG
	varying float vFogDepth;
#endif`,Jm=`#ifdef USE_FOG
	#ifdef FOG_EXP2
		float fogFactor = 1.0 - exp( - fogDensity * fogDensity * vFogDepth * vFogDepth );
	#else
		float fogFactor = smoothstep( fogNear, fogFar, vFogDepth );
	#endif
	gl_FragColor.rgb = mix( gl_FragColor.rgb, fogColor, fogFactor );
#endif`,$m=`#ifdef USE_FOG
	uniform vec3 fogColor;
	varying float vFogDepth;
	#ifdef FOG_EXP2
		uniform float fogDensity;
	#else
		uniform float fogNear;
		uniform float fogFar;
	#endif
#endif`,Km=`#ifdef USE_GRADIENTMAP
	uniform sampler2D gradientMap;
#endif
vec3 getGradientIrradiance( vec3 normal, vec3 lightDirection ) {
	float dotNL = dot( normal, lightDirection );
	vec2 coord = vec2( dotNL * 0.5 + 0.5, 0.0 );
	#ifdef USE_GRADIENTMAP
		return vec3( texture2D( gradientMap, coord ).r );
	#else
		vec2 fw = fwidth( coord ) * 0.5;
		return mix( vec3( 0.7 ), vec3( 1.0 ), smoothstep( 0.7 - fw.x, 0.7 + fw.x, coord.x ) );
	#endif
}`,Qm=`#ifdef USE_LIGHTMAP
	uniform sampler2D lightMap;
	uniform float lightMapIntensity;
#endif`,jm=`LambertMaterial material;
material.diffuseColor = diffuseColor.rgb;
material.specularStrength = specularStrength;`,tg=`varying vec3 vViewPosition;
struct LambertMaterial {
	vec3 diffuseColor;
	float specularStrength;
};
void RE_Direct_Lambert( const in IncidentLight directLight, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in LambertMaterial material, inout ReflectedLight reflectedLight ) {
	float dotNL = saturate( dot( geometryNormal, directLight.direction ) );
	vec3 irradiance = dotNL * directLight.color;
	reflectedLight.directDiffuse += irradiance * BRDF_Lambert( material.diffuseColor );
}
void RE_IndirectDiffuse_Lambert( const in vec3 irradiance, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in LambertMaterial material, inout ReflectedLight reflectedLight ) {
	reflectedLight.indirectDiffuse += irradiance * BRDF_Lambert( material.diffuseColor );
}
#define RE_Direct				RE_Direct_Lambert
#define RE_IndirectDiffuse		RE_IndirectDiffuse_Lambert`,eg=`uniform bool receiveShadow;
uniform vec3 ambientLightColor;
#if defined( USE_LIGHT_PROBES )
	uniform vec3 lightProbe[ 9 ];
#endif
vec3 shGetIrradianceAt( in vec3 normal, in vec3 shCoefficients[ 9 ] ) {
	float x = normal.x, y = normal.y, z = normal.z;
	vec3 result = shCoefficients[ 0 ] * 0.886227;
	result += shCoefficients[ 1 ] * 2.0 * 0.511664 * y;
	result += shCoefficients[ 2 ] * 2.0 * 0.511664 * z;
	result += shCoefficients[ 3 ] * 2.0 * 0.511664 * x;
	result += shCoefficients[ 4 ] * 2.0 * 0.429043 * x * y;
	result += shCoefficients[ 5 ] * 2.0 * 0.429043 * y * z;
	result += shCoefficients[ 6 ] * ( 0.743125 * z * z - 0.247708 );
	result += shCoefficients[ 7 ] * 2.0 * 0.429043 * x * z;
	result += shCoefficients[ 8 ] * 0.429043 * ( x * x - y * y );
	return result;
}
vec3 getLightProbeIrradiance( const in vec3 lightProbe[ 9 ], const in vec3 normal ) {
	vec3 worldNormal = transformNormalByInverseViewMatrix( normal, viewMatrix );
	vec3 irradiance = shGetIrradianceAt( worldNormal, lightProbe );
	return irradiance;
}
vec3 getAmbientLightIrradiance( const in vec3 ambientLightColor ) {
	vec3 irradiance = ambientLightColor;
	return irradiance;
}
float getDistanceAttenuation( const in float lightDistance, const in float cutoffDistance, const in float decayExponent ) {
	float distanceFalloff = 1.0 / max( pow( lightDistance, decayExponent ), 0.01 );
	if ( cutoffDistance > 0.0 ) {
		distanceFalloff *= pow2( saturate( 1.0 - pow4( lightDistance / cutoffDistance ) ) );
	}
	return distanceFalloff;
}
float getSpotAttenuation( const in float coneCosine, const in float penumbraCosine, const in float angleCosine ) {
	return smoothstep( coneCosine, penumbraCosine, angleCosine );
}
#if NUM_SUN_LIGHTS > 0
	struct SunLight {
		vec3 direction;
		vec3 color;
	};
	uniform SunLight sunLights[ NUM_SUN_LIGHTS ];
	void getSunLightInfo( const in SunLight sunLight, out IncidentLight light ) {
		light.color = sunLight.color;
		light.direction = sunLight.direction;
		light.visible = true;
	}
#endif
#if NUM_DIR_LIGHTS > 0
	struct DirectionalLight {
		vec3 direction;
		vec3 color;
	};
	uniform DirectionalLight directionalLights[ NUM_DIR_LIGHTS ];
	void getDirectionalLightInfo( const in DirectionalLight directionalLight, out IncidentLight light ) {
		light.color = directionalLight.color;
		light.direction = directionalLight.direction;
		light.visible = true;
	}
#endif
#if NUM_POINT_LIGHTS > 0
	struct PointLight {
		vec3 position;
		vec3 color;
		float distance;
		float decay;
	};
	uniform PointLight pointLights[ NUM_POINT_LIGHTS ];
	void getPointLightInfo( const in PointLight pointLight, const in vec3 geometryPosition, out IncidentLight light ) {
		vec3 lVector = pointLight.position - geometryPosition;
		light.direction = normalize( lVector );
		float lightDistance = length( lVector );
		light.color = pointLight.color;
		light.color *= getDistanceAttenuation( lightDistance, pointLight.distance, pointLight.decay );
		light.visible = ( light.color != vec3( 0.0 ) );
	}
#endif
#if NUM_SPOT_LIGHTS > 0
	struct SpotLight {
		vec3 position;
		vec3 direction;
		vec3 color;
		float distance;
		float decay;
		float coneCos;
		float penumbraCos;
	};
	uniform SpotLight spotLights[ NUM_SPOT_LIGHTS ];
	void getSpotLightInfo( const in SpotLight spotLight, const in vec3 geometryPosition, out IncidentLight light ) {
		vec3 lVector = spotLight.position - geometryPosition;
		light.direction = normalize( lVector );
		float angleCos = dot( light.direction, spotLight.direction );
		float spotAttenuation = getSpotAttenuation( spotLight.coneCos, spotLight.penumbraCos, angleCos );
		if ( spotAttenuation > 0.0 ) {
			float lightDistance = length( lVector );
			light.color = spotLight.color * spotAttenuation;
			light.color *= getDistanceAttenuation( lightDistance, spotLight.distance, spotLight.decay );
			light.visible = ( light.color != vec3( 0.0 ) );
		} else {
			light.color = vec3( 0.0 );
			light.visible = false;
		}
	}
#endif
#if NUM_RECT_AREA_LIGHTS > 0
	struct RectAreaLight {
		vec3 color;
		vec3 position;
		vec3 halfWidth;
		vec3 halfHeight;
	};
	uniform sampler2D ltc_1;	uniform sampler2D ltc_2;
	uniform RectAreaLight rectAreaLights[ NUM_RECT_AREA_LIGHTS ];
#endif
#if NUM_HEMI_LIGHTS > 0
	struct HemisphereLight {
		vec3 direction;
		vec3 skyColor;
		vec3 groundColor;
	};
	uniform HemisphereLight hemisphereLights[ NUM_HEMI_LIGHTS ];
	vec3 getHemisphereLightIrradiance( const in HemisphereLight hemiLight, const in vec3 normal ) {
		float dotNL = dot( normal, hemiLight.direction );
		float hemiDiffuseWeight = 0.5 * dotNL + 0.5;
		vec3 irradiance = mix( hemiLight.groundColor, hemiLight.skyColor, hemiDiffuseWeight );
		return irradiance;
	}
#endif
#include <lightprobes_pars_fragment>`,ng=`#ifdef USE_ENVMAP
	vec3 getIBLIrradiance( const in vec3 normal ) {
		#ifdef ENVMAP_TYPE_PMREM
			vec3 worldNormal = transformNormalByInverseViewMatrix( normal, viewMatrix );
			vec4 envMapColor = textureLod( envMap, envMapRotation * worldNormal, ENVMAP_MAX_LOD );
			return PI * envMapColor.rgb * envMapIntensity;
		#else
			return vec3( 0.0 );
		#endif
	}
	vec3 getIBLRadiance( const in vec3 viewDir, const in vec3 normal, const in float roughness ) {
		#ifdef ENVMAP_TYPE_PMREM
			vec3 reflectVec = reflect( - viewDir, normal );
			reflectVec = normalize( mix( reflectVec, normal, pow4( roughness ) ) );
			reflectVec = transformDirectionByInverseViewMatrix( reflectVec, viewMatrix );
			vec4 envMapColor = textureLod( envMap, envMapRotation * reflectVec, roughnessToMip( roughness ) );
			return envMapColor.rgb * envMapIntensity;
		#else
			return vec3( 0.0 );
		#endif
	}
	#ifdef USE_RETROREFLECTION
		vec3 getIBLRetroRadiance( const in vec3 viewDir, const in vec3 normal, const in float roughness ) {
			#ifdef ENVMAP_TYPE_PMREM
				vec3 retroVec = normalize( mix( viewDir, normal, pow4( roughness ) ) );
				retroVec = transformDirectionByInverseViewMatrix( retroVec, viewMatrix );
				vec4 envMapColor = textureLod( envMap, envMapRotation * retroVec, roughnessToMip( roughness ) );
				return envMapColor.rgb * envMapIntensity;
			#else
				return vec3( 0.0 );
			#endif
		}
	#endif
	#ifdef USE_ANISOTROPY
		vec3 getIBLAnisotropyRadiance( const in vec3 viewDir, const in vec3 normal, const in float roughness, const in vec3 bitangent, const in float anisotropy ) {
			#ifdef ENVMAP_TYPE_PMREM
				vec3 bentNormal = cross( bitangent, viewDir );
				bentNormal = normalize( cross( bentNormal, bitangent ) );
				bentNormal = normalize( mix( bentNormal, normal, pow2( pow2( 1.0 - anisotropy * ( 1.0 - roughness ) ) ) ) );
				return getIBLRadiance( viewDir, bentNormal, roughness );
			#else
				return vec3( 0.0 );
			#endif
		}
		#ifdef USE_RETROREFLECTION
			vec3 getIBLAnisotropyRetroRadiance( const in vec3 viewDir, const in vec3 normal, const in float roughness, const in vec3 bitangent, const in float anisotropy ) {
				#ifdef ENVMAP_TYPE_PMREM
					vec3 bentNormal = cross( bitangent, viewDir );
					bentNormal = normalize( cross( bentNormal, bitangent ) );
					bentNormal = normalize( mix( bentNormal, normal, pow2( pow2( 1.0 - anisotropy * ( 1.0 - roughness ) ) ) ) );
					return getIBLRetroRadiance( viewDir, bentNormal, roughness );
				#else
					return vec3( 0.0 );
				#endif
			}
		#endif
	#endif
#endif`,ig=`ToonMaterial material;
material.diffuseColor = diffuseColor.rgb;`,sg=`varying vec3 vViewPosition;
struct ToonMaterial {
	vec3 diffuseColor;
};
void RE_Direct_Toon( const in IncidentLight directLight, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in ToonMaterial material, inout ReflectedLight reflectedLight ) {
	vec3 irradiance = getGradientIrradiance( geometryNormal, directLight.direction ) * directLight.color;
	reflectedLight.directDiffuse += irradiance * BRDF_Lambert( material.diffuseColor );
}
void RE_IndirectDiffuse_Toon( const in vec3 irradiance, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in ToonMaterial material, inout ReflectedLight reflectedLight ) {
	reflectedLight.indirectDiffuse += irradiance * BRDF_Lambert( material.diffuseColor );
}
#define RE_Direct				RE_Direct_Toon
#define RE_IndirectDiffuse		RE_IndirectDiffuse_Toon`,rg=`BlinnPhongMaterial material;
material.diffuseColor = diffuseColor.rgb;
material.specularColor = specular;
material.specularShininess = shininess;
material.specularStrength = specularStrength;`,ag=`varying vec3 vViewPosition;
struct BlinnPhongMaterial {
	vec3 diffuseColor;
	vec3 specularColor;
	float specularShininess;
	float specularStrength;
};
void RE_Direct_BlinnPhong( const in IncidentLight directLight, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in BlinnPhongMaterial material, inout ReflectedLight reflectedLight ) {
	float dotNL = saturate( dot( geometryNormal, directLight.direction ) );
	vec3 irradiance = dotNL * directLight.color;
	reflectedLight.directDiffuse += irradiance * BRDF_Lambert( material.diffuseColor );
	reflectedLight.directSpecular += irradiance * BRDF_BlinnPhong( directLight.direction, geometryViewDir, geometryNormal, material.specularColor, material.specularShininess ) * material.specularStrength;
}
void RE_IndirectDiffuse_BlinnPhong( const in vec3 irradiance, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in BlinnPhongMaterial material, inout ReflectedLight reflectedLight ) {
	reflectedLight.indirectDiffuse += irradiance * BRDF_Lambert( material.diffuseColor );
}
#define RE_Direct				RE_Direct_BlinnPhong
#define RE_IndirectDiffuse		RE_IndirectDiffuse_BlinnPhong`,og=`PhysicalMaterial material;
material.diffuseColor = diffuseColor.rgb;
material.diffuseContribution = diffuseColor.rgb * ( 1.0 - metalnessFactor );
material.metalness = metalnessFactor;
vec3 dxy = max( abs( dFdx( nonPerturbedNormal ) ), abs( dFdy( nonPerturbedNormal ) ) );
float geometryRoughness = max( max( dxy.x, dxy.y ), dxy.z );
material.roughness = max( roughnessFactor, 0.045 );
material.roughness += geometryRoughness;
material.roughness = min( material.roughness, 1.0 );
#ifdef USE_DIFFUSE_ROUGHNESS
	float diffuseRoughnessFactor = diffuseRoughness;
	#ifdef USE_DIFFUSE_ROUGHNESSMAP
		diffuseRoughnessFactor *= texture2D( diffuseRoughnessMap, vDiffuseRoughnessMapUv ).r;
	#endif
	material.diffuseRoughness = saturate( diffuseRoughnessFactor );
#endif
#ifdef IOR
	material.ior = ior;
	#ifdef USE_SPECULAR
		float specularIntensityFactor = specularIntensity;
		vec3 specularColorFactor = specularColor;
		#ifdef USE_SPECULAR_COLORMAP
			specularColorFactor *= texture2D( specularColorMap, vSpecularColorMapUv ).rgb;
		#endif
		#ifdef USE_SPECULAR_INTENSITYMAP
			specularIntensityFactor *= texture2D( specularIntensityMap, vSpecularIntensityMapUv ).a;
		#endif
		material.specularF90 = mix( specularIntensityFactor, 1.0, metalnessFactor );
	#else
		float specularIntensityFactor = 1.0;
		vec3 specularColorFactor = vec3( 1.0 );
		material.specularF90 = 1.0;
	#endif
	material.specularColor = min( pow2( ( material.ior - 1.0 ) / ( material.ior + 1.0 ) ) * specularColorFactor, vec3( 1.0 ) ) * specularIntensityFactor;
	material.specularColorBlended = mix( material.specularColor, diffuseColor.rgb, metalnessFactor );
#else
	material.specularColor = vec3( 0.04 );
	material.specularColorBlended = mix( material.specularColor, diffuseColor.rgb, metalnessFactor );
	material.specularF90 = 1.0;
#endif
#ifdef USE_CLEARCOAT
	material.clearcoat = clearcoat;
	material.clearcoatRoughness = clearcoatRoughness;
	material.clearcoatF0 = vec3( 0.04 );
	material.clearcoatF90 = 1.0;
	#ifdef USE_CLEARCOATMAP
		material.clearcoat *= texture2D( clearcoatMap, vClearcoatMapUv ).x;
	#endif
	#ifdef USE_CLEARCOAT_ROUGHNESSMAP
		material.clearcoatRoughness *= texture2D( clearcoatRoughnessMap, vClearcoatRoughnessMapUv ).y;
	#endif
	material.clearcoat = saturate( material.clearcoat );	material.clearcoatRoughness = max( material.clearcoatRoughness, 0.045 );
	material.clearcoatRoughness += geometryRoughness;
	material.clearcoatRoughness = min( material.clearcoatRoughness, 1.0 );
#endif
#ifdef USE_DISPERSION
	material.dispersion = dispersion;
#endif
#ifdef USE_RETROREFLECTION
	material.retroreflectivity = retroreflectivity;
#endif
#ifdef USE_IRIDESCENCE
	material.iridescence = iridescence;
	material.iridescenceIOR = iridescenceIOR;
	#ifdef USE_IRIDESCENCEMAP
		material.iridescence *= texture2D( iridescenceMap, vIridescenceMapUv ).r;
	#endif
	#ifdef USE_IRIDESCENCE_THICKNESSMAP
		material.iridescenceThickness = (iridescenceThicknessMaximum - iridescenceThicknessMinimum) * texture2D( iridescenceThicknessMap, vIridescenceThicknessMapUv ).g + iridescenceThicknessMinimum;
	#else
		material.iridescenceThickness = iridescenceThicknessMaximum;
	#endif
#endif
#ifdef USE_SHEEN
	material.sheenColor = sheenColor;
	#ifdef USE_SHEEN_COLORMAP
		material.sheenColor *= texture2D( sheenColorMap, vSheenColorMapUv ).rgb;
	#endif
	material.sheenRoughness = clamp( sheenRoughness, 0.0001, 1.0 );
	#ifdef USE_SHEEN_ROUGHNESSMAP
		material.sheenRoughness *= texture2D( sheenRoughnessMap, vSheenRoughnessMapUv ).a;
	#endif
#endif
#ifdef USE_ANISOTROPY
	#ifdef USE_ANISOTROPYMAP
		mat2 anisotropyMat = mat2( anisotropyVector.x, anisotropyVector.y, - anisotropyVector.y, anisotropyVector.x );
		vec3 anisotropyPolar = texture2D( anisotropyMap, vAnisotropyMapUv ).rgb;
		vec2 anisotropyV = anisotropyMat * normalize( 2.0 * anisotropyPolar.rg - vec2( 1.0 ) ) * anisotropyPolar.b;
	#else
		vec2 anisotropyV = anisotropyVector;
	#endif
	material.anisotropy = length( anisotropyV );
	if( material.anisotropy == 0.0 ) {
		anisotropyV = vec2( 1.0, 0.0 );
	} else {
		anisotropyV /= material.anisotropy;
		material.anisotropy = saturate( material.anisotropy );
	}
	material.alphaT = mix( pow2( material.roughness ), 1.0, pow2( material.anisotropy ) );
	material.anisotropyT = tbn[ 0 ] * anisotropyV.x + tbn[ 1 ] * anisotropyV.y;
	material.anisotropyB = tbn[ 1 ] * anisotropyV.x - tbn[ 0 ] * anisotropyV.y;
#endif`,lg=`uniform sampler2D dfgLUT;
struct PhysicalMaterial {
	vec3 diffuseColor;
	vec3 diffuseContribution;
	vec3 specularColor;
	vec3 specularColorBlended;
	float roughness;
	float metalness;
	float specularF90;
	float dispersion;
	vec2 dfg;
	vec3 multiScatteringCompensation;
	#ifdef USE_DIFFUSE_ROUGHNESS
		float diffuseRoughness;
	#endif
	#ifdef USE_RETROREFLECTION
		float retroreflectivity;
	#endif
	#ifdef USE_CLEARCOAT
		float clearcoat;
		float clearcoatRoughness;
		vec3 clearcoatF0;
		float clearcoatF90;
	#endif
	#ifdef USE_IRIDESCENCE
		float iridescence;
		float iridescenceIOR;
		float iridescenceThickness;
		vec3 iridescenceFresnel;
		vec3 iridescenceF0Dielectric;
		vec3 iridescenceF0Metallic;
	#endif
	#ifdef USE_SHEEN
		vec3 sheenColor;
		float sheenRoughness;
	#endif
	#ifdef IOR
		float ior;
	#endif
	#ifdef USE_TRANSMISSION
		float transmission;
		float transmissionAlpha;
		float thickness;
		float attenuationDistance;
		vec3 attenuationColor;
	#endif
	#ifdef USE_ANISOTROPY
		float anisotropy;
		float alphaT;
		vec3 anisotropyT;
		vec3 anisotropyB;
	#endif
};
vec3 clearcoatSpecularDirect = vec3( 0.0 );
vec3 clearcoatSpecularIndirect = vec3( 0.0 );
vec3 sheenSpecularDirect = vec3( 0.0 );
vec3 sheenSpecularIndirect = vec3(0.0 );
vec3 Schlick_to_F0( const in vec3 f, const in float f90, const in float dotVH ) {
    float x = clamp( 1.0 - dotVH, 0.0, 1.0 );
    float x2 = x * x;
    float x5 = clamp( x * x2 * x2, 0.0, 0.9999 );
    return ( f - vec3( f90 ) * x5 ) / ( 1.0 - x5 );
}
#ifdef USE_DIFFUSE_ROUGHNESS
	const float EON_EPSILON = 1e-7;
	float FON_DirectionalAlbedo( const in float mu, const in float roughness, const in float A ) {
		float muComp = 1.0 - mu;
		float gOverPi = muComp * ( 0.0571085289 + muComp * ( 0.491881867 + muComp * ( - 0.332181442 + muComp * 0.0714429953 ) ) );
		return A * ( 1.0 + roughness * gOverPi );
	}
	vec3 BRDF_EON( const in vec3 lightDir, const in vec3 viewDir, const in vec3 normal, const in vec3 diffuseColor, const in float roughness ) {
		vec3 rho = saturate( diffuseColor );
		if ( roughness <= EON_EPSILON ) return BRDF_Lambert( rho );
		float dotNL = saturate( dot( normal, lightDir ) );
		float dotNV = saturate( dot( normal, viewDir ) );
		float s = dot( lightDir, viewDir ) - dotNL * dotNV;
		float sOverT = ( s > 0.0 ) ? s / max( max( dotNL, dotNV ), EON_EPSILON ) : s;
		float A = 1.0 / ( 1.0 + ( 0.5 - 2.0 / ( 3.0 * PI ) ) * roughness );
		vec3 singleScatter = rho * RECIPROCAL_PI * A * ( 1.0 + roughness * sOverT );
		float averageAlbedo = A * ( 1.0 + ( 2.0 / 3.0 - 28.0 / ( 15.0 * PI ) ) * roughness );
		float albedoV = FON_DirectionalAlbedo( dotNV, roughness, A );
		float albedoL = FON_DirectionalAlbedo( dotNL, roughness, A );
		vec3 rhoMultiScatter = rho * rho * averageAlbedo / max( vec3( EON_EPSILON ), vec3( 1.0 ) - rho * ( 1.0 - averageAlbedo ) );
		vec3 multiScatter = rhoMultiScatter * RECIPROCAL_PI
			* max( EON_EPSILON, 1.0 - albedoV )
			* max( EON_EPSILON, 1.0 - albedoL )
			/ max( EON_EPSILON, 1.0 - averageAlbedo );
		return singleScatter + multiScatter;
	}
	vec3 EON_DirectionalAlbedo( const in vec3 diffuseColor, const in float roughness, const in float dotNV ) {
		vec3 rho = saturate( diffuseColor );
		if ( roughness <= EON_EPSILON ) return rho;
		float A = 1.0 / ( 1.0 + ( 0.5 - 2.0 / ( 3.0 * PI ) ) * roughness );
		float directionalAlbedo = FON_DirectionalAlbedo( dotNV, roughness, A );
		float averageAlbedo = A * ( 1.0 + ( 2.0 / 3.0 - 28.0 / ( 15.0 * PI ) ) * roughness );
		vec3 rhoMultiScatter = rho * rho * averageAlbedo / max( vec3( EON_EPSILON ), vec3( 1.0 ) - rho * ( 1.0 - averageAlbedo ) );
		return rho * directionalAlbedo + rhoMultiScatter * ( 1.0 - directionalAlbedo );
	}
#endif
float V_GGX_SmithCorrelated( const in float alpha, const in float dotNL, const in float dotNV ) {
	float a2 = pow2( alpha );
	float gv = dotNL * sqrt( a2 + ( 1.0 - a2 ) * pow2( dotNV ) );
	float gl = dotNV * sqrt( a2 + ( 1.0 - a2 ) * pow2( dotNL ) );
	return 0.5 / max( gv + gl, EPSILON );
}
float D_GGX( const in float alpha, const in float dotNH ) {
	float a2 = pow2( alpha );
	float denom = pow2( dotNH ) * ( a2 - 1.0 ) + 1.0;
	return RECIPROCAL_PI * a2 / pow2( denom );
}
#ifdef USE_ANISOTROPY
	float V_GGX_SmithCorrelated_Anisotropic( const in float alphaT, const in float alphaB, const in float dotTV, const in float dotBV, const in float dotTL, const in float dotBL, const in float dotNV, const in float dotNL ) {
		float gv = dotNL * length( vec3( alphaT * dotTV, alphaB * dotBV, dotNV ) );
		float gl = dotNV * length( vec3( alphaT * dotTL, alphaB * dotBL, dotNL ) );
		return 0.5 / max( gv + gl, EPSILON );
	}
	float D_GGX_Anisotropic( const in float alphaT, const in float alphaB, const in float dotNH, const in float dotTH, const in float dotBH ) {
		float a2 = alphaT * alphaB;
		highp vec3 v = vec3( alphaB * dotTH, alphaT * dotBH, a2 * dotNH );
		highp float v2 = dot( v, v );
		float w2 = a2 / v2;
		return RECIPROCAL_PI * a2 * pow2 ( w2 );
	}
#endif
#ifdef USE_CLEARCOAT
	vec3 BRDF_GGX_Clearcoat( const in vec3 lightDir, const in vec3 viewDir, const in vec3 normal, const in PhysicalMaterial material) {
		vec3 f0 = material.clearcoatF0;
		float f90 = material.clearcoatF90;
		float roughness = max( material.clearcoatRoughness, 0.045 );
		float alpha = pow2( roughness );
		vec3 halfDir = normalize( lightDir + viewDir );
		float dotNL = saturate( dot( normal, lightDir ) );
		float dotNV = saturate( dot( normal, viewDir ) );
		float dotNH = saturate( dot( normal, halfDir ) );
		float dotVH = saturate( dot( viewDir, halfDir ) );
		vec3 F = F_Schlick( f0, f90, dotVH );
		float V = V_GGX_SmithCorrelated( alpha, dotNL, dotNV );
		float D = D_GGX( alpha, dotNH );
		return F * ( V * D );
	}
#endif
vec3 BRDF_GGX( const in vec3 lightDir, const in vec3 viewDir, const in vec3 normal, const in PhysicalMaterial material ) {
	vec3 f0 = material.specularColorBlended;
	float f90 = material.specularF90;
	float roughness = max( material.roughness, 0.045 );
	float alpha = pow2( roughness );
	vec3 halfDir = normalize( lightDir + viewDir );
	float dotNL = saturate( dot( normal, lightDir ) );
	float dotNV = saturate( dot( normal, viewDir ) );
	float dotNH = saturate( dot( normal, halfDir ) );
	float dotVH = saturate( dot( viewDir, halfDir ) );
	vec3 F = F_Schlick( f0, f90, dotVH );
	#ifdef USE_IRIDESCENCE
		F = mix( F, material.iridescenceFresnel, material.iridescence );
	#endif
	#ifdef USE_ANISOTROPY
		float dotTL = dot( material.anisotropyT, lightDir );
		float dotTV = dot( material.anisotropyT, viewDir );
		float dotTH = dot( material.anisotropyT, halfDir );
		float dotBL = dot( material.anisotropyB, lightDir );
		float dotBV = dot( material.anisotropyB, viewDir );
		float dotBH = dot( material.anisotropyB, halfDir );
		float alphaT = max( material.alphaT, alpha );
		float V = V_GGX_SmithCorrelated_Anisotropic( alphaT, alpha, dotTV, dotBV, dotTL, dotBL, dotNV, dotNL );
		float D = D_GGX_Anisotropic( alphaT, alpha, dotNH, dotTH, dotBH );
	#else
		float V = V_GGX_SmithCorrelated( alpha, dotNL, dotNV );
		float D = D_GGX( alpha, dotNH );
	#endif
	return F * ( V * D );
}
vec2 LTC_Uv( const in vec3 N, const in vec3 V, const in float roughness ) {
	const float LUT_SIZE = 64.0;
	const float LUT_SCALE = ( LUT_SIZE - 1.0 ) / LUT_SIZE;
	const float LUT_BIAS = 0.5 / LUT_SIZE;
	float dotNV = saturate( dot( N, V ) );
	vec2 uv = vec2( roughness, sqrt( 1.0 - dotNV ) );
	uv = uv * LUT_SCALE + LUT_BIAS;
	return uv;
}
float LTC_ClippedSphereFormFactor( const in vec3 f ) {
	float l = length( f );
	return max( ( l * l + f.z ) / ( l + 1.0 ), 0.0 );
}
vec3 LTC_EdgeVectorFormFactor( const in vec3 v1, const in vec3 v2 ) {
	float x = dot( v1, v2 );
	float y = abs( x );
	float a = 0.8543985 + ( 0.4965155 + 0.0145206 * y ) * y;
	float b = 3.4175940 + ( 4.1616724 + y ) * y;
	float v = a / b;
	float theta_sintheta = ( x > 0.0 ) ? v : 0.5 * inversesqrt( max( 1.0 - x * x, 1e-7 ) ) - v;
	return cross( v1, v2 ) * theta_sintheta;
}
vec3 LTC_Evaluate( const in vec3 N, const in vec3 V, const in vec3 P, const in mat3 mInv, const in vec3 rectCoords[ 4 ] ) {
	vec3 v1 = rectCoords[ 1 ] - rectCoords[ 0 ];
	vec3 v2 = rectCoords[ 3 ] - rectCoords[ 0 ];
	vec3 lightNormal = cross( v1, v2 );
	if( dot( lightNormal, P - rectCoords[ 0 ] ) < 0.0 ) return vec3( 0.0 );
	vec3 T1, T2;
	T1 = normalize( V - N * dot( V, N ) );
	T2 = - cross( N, T1 );
	mat3 mat = mInv * transpose( mat3( T1, T2, N ) );
	vec3 coords[ 4 ];
	coords[ 0 ] = mat * ( rectCoords[ 0 ] - P );
	coords[ 1 ] = mat * ( rectCoords[ 1 ] - P );
	coords[ 2 ] = mat * ( rectCoords[ 2 ] - P );
	coords[ 3 ] = mat * ( rectCoords[ 3 ] - P );
	coords[ 0 ] = normalize( coords[ 0 ] );
	coords[ 1 ] = normalize( coords[ 1 ] );
	coords[ 2 ] = normalize( coords[ 2 ] );
	coords[ 3 ] = normalize( coords[ 3 ] );
	vec3 vectorFormFactor = vec3( 0.0 );
	vectorFormFactor += LTC_EdgeVectorFormFactor( coords[ 0 ], coords[ 1 ] );
	vectorFormFactor += LTC_EdgeVectorFormFactor( coords[ 1 ], coords[ 2 ] );
	vectorFormFactor += LTC_EdgeVectorFormFactor( coords[ 2 ], coords[ 3 ] );
	vectorFormFactor += LTC_EdgeVectorFormFactor( coords[ 3 ], coords[ 0 ] );
	float result = LTC_ClippedSphereFormFactor( vectorFormFactor );
	return vec3( result );
}
#if defined( USE_SHEEN )
float D_Charlie( float roughness, float dotNH ) {
	float alpha = pow2( roughness );
	float invAlpha = 1.0 / alpha;
	float cos2h = dotNH * dotNH;
	float sin2h = max( 1.0 - cos2h, 0.0078125 );
	return ( 2.0 + invAlpha ) * pow( sin2h, invAlpha * 0.5 ) / ( 2.0 * PI );
}
float V_Neubelt( float dotNV, float dotNL ) {
	return saturate( 1.0 / ( 4.0 * ( dotNL + dotNV - dotNL * dotNV ) ) );
}
vec3 BRDF_Sheen( const in vec3 lightDir, const in vec3 viewDir, const in vec3 normal, vec3 sheenColor, const in float sheenRoughness ) {
	vec3 halfDir = normalize( lightDir + viewDir );
	float dotNL = saturate( dot( normal, lightDir ) );
	float dotNV = saturate( dot( normal, viewDir ) );
	float dotNH = saturate( dot( normal, halfDir ) );
	float D = D_Charlie( sheenRoughness, dotNH );
	float V = V_Neubelt( dotNV, dotNL );
	return sheenColor * ( D * V );
}
#endif
float IBLSheenBRDF( const in vec3 normal, const in vec3 viewDir, const in float roughness ) {
	float dotNV = saturate( dot( normal, viewDir ) );
	float r2 = roughness * roughness;
	float rInv = 1.0 / ( roughness + 0.1 );
	float a = -1.9362 + 1.0678 * roughness + 0.4573 * r2 - 0.8469 * rInv;
	float b = -0.6014 + 0.5538 * roughness - 0.4670 * r2 - 0.1255 * rInv;
	float DG = exp( a * dotNV + b );
	return saturate( DG );
}
vec3 EnvironmentBRDF( const in vec3 normal, const in vec3 viewDir, const in vec3 specularColor, const in float specularF90, const in float roughness ) {
	float dotNV = saturate( dot( normal, viewDir ) );
	vec2 fab = texture2D( dfgLUT, vec2( roughness, dotNV ) ).rg;
	return specularColor * fab.x + specularF90 * fab.y;
}
#ifdef USE_IRIDESCENCE
void computeMultiscatteringIridescence( const in vec2 fab, const in vec3 specularColor, const in float specularF90, const in float iridescence, const in vec3 iridescenceF0, inout vec3 singleScatter, inout vec3 multiScatter ) {
#else
void computeMultiscattering( const in vec2 fab, const in vec3 specularColor, const in float specularF90, inout vec3 singleScatter, inout vec3 multiScatter ) {
#endif
	#ifdef USE_IRIDESCENCE
		vec3 Fr = mix( specularColor, iridescenceF0, iridescence );
	#else
		vec3 Fr = specularColor;
	#endif
	vec3 FssEss = Fr * fab.x + specularF90 * fab.y;
	float Ess = fab.x + fab.y;
	float Ems = 1.0 - Ess;
	vec3 Favg = Fr + ( 1.0 - Fr ) * 0.047619;	vec3 Fms = FssEss * Favg / ( 1.0 - Ems * Favg );
	singleScatter += FssEss;
	multiScatter += Fms * Ems;
}
#if NUM_RECT_AREA_LIGHTS > 0
	void RE_Direct_RectArea_Physical( const in RectAreaLight rectAreaLight, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in PhysicalMaterial material, inout ReflectedLight reflectedLight ) {
		vec3 normal = geometryNormal;
		vec3 viewDir = geometryViewDir;
		vec3 position = geometryPosition;
		vec3 lightPos = rectAreaLight.position;
		vec3 halfWidth = rectAreaLight.halfWidth;
		vec3 halfHeight = rectAreaLight.halfHeight;
		vec3 lightColor = rectAreaLight.color;
		float roughness = material.roughness;
		vec3 rectCoords[ 4 ];
		rectCoords[ 0 ] = lightPos + halfWidth - halfHeight;		rectCoords[ 1 ] = lightPos - halfWidth - halfHeight;
		rectCoords[ 2 ] = lightPos - halfWidth + halfHeight;
		rectCoords[ 3 ] = lightPos + halfWidth + halfHeight;
		vec2 uv = LTC_Uv( normal, viewDir, roughness );
		vec4 t1 = texture2D( ltc_1, uv );
		vec4 t2 = texture2D( ltc_2, uv );
		mat3 mInv = mat3(
			vec3( t1.x, 0, t1.y ),
			vec3(    0, 1,    0 ),
			vec3( t1.z, 0, t1.w )
		);
		vec3 fresnel = ( material.specularColorBlended * t2.x + ( material.specularF90 - material.specularColorBlended ) * t2.y );
		reflectedLight.directSpecular += lightColor * fresnel * LTC_Evaluate( normal, viewDir, position, mInv, rectCoords );
		reflectedLight.directDiffuse += lightColor * material.diffuseContribution * LTC_Evaluate( normal, viewDir, position, mat3( 1.0 ), rectCoords );
		#ifdef USE_CLEARCOAT
			vec3 Ncc = geometryClearcoatNormal;
			vec2 uvClearcoat = LTC_Uv( Ncc, viewDir, material.clearcoatRoughness );
			vec4 t1Clearcoat = texture2D( ltc_1, uvClearcoat );
			vec4 t2Clearcoat = texture2D( ltc_2, uvClearcoat );
			mat3 mInvClearcoat = mat3(
				vec3( t1Clearcoat.x, 0, t1Clearcoat.y ),
				vec3(             0, 1,             0 ),
				vec3( t1Clearcoat.z, 0, t1Clearcoat.w )
			);
			vec3 fresnelClearcoat = material.clearcoatF0 * t2Clearcoat.x + ( material.clearcoatF90 - material.clearcoatF0 ) * t2Clearcoat.y;
			clearcoatSpecularDirect += lightColor * fresnelClearcoat * LTC_Evaluate( Ncc, viewDir, position, mInvClearcoat, rectCoords );
		#endif
	}
#endif
void RE_Direct_Physical( const in IncidentLight directLight, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in PhysicalMaterial material, inout ReflectedLight reflectedLight ) {
	float dotNL = saturate( dot( geometryNormal, directLight.direction ) );
	vec3 irradiance = dotNL * directLight.color;
	#ifdef USE_CLEARCOAT
		float dotNLcc = saturate( dot( geometryClearcoatNormal, directLight.direction ) );
		vec3 ccIrradiance = dotNLcc * directLight.color;
		clearcoatSpecularDirect += ccIrradiance * BRDF_GGX_Clearcoat( directLight.direction, geometryViewDir, geometryClearcoatNormal, material );
	#endif
	#ifdef USE_SHEEN
 
 		sheenSpecularDirect += irradiance * BRDF_Sheen( directLight.direction, geometryViewDir, geometryNormal, material.sheenColor, material.sheenRoughness );
 
 		float sheenAlbedoV = IBLSheenBRDF( geometryNormal, geometryViewDir, material.sheenRoughness );
 		float sheenAlbedoL = IBLSheenBRDF( geometryNormal, directLight.direction, material.sheenRoughness );
 
 		float sheenEnergyComp = 1.0 - max3( material.sheenColor ) * max( sheenAlbedoV, sheenAlbedoL );
 
 		irradiance *= sheenEnergyComp;
 
 	#endif
	vec3 specularBRDF = BRDF_GGX( directLight.direction, geometryViewDir, geometryNormal, material );
	#ifdef USE_RETROREFLECTION
		vec3 retroViewDir = reflect( - geometryViewDir, geometryNormal );
		vec3 retroSpecularBRDF = BRDF_GGX( directLight.direction, retroViewDir, geometryNormal, material );
		specularBRDF = mix( specularBRDF, retroSpecularBRDF, saturate( material.retroreflectivity ) );
	#endif
	reflectedLight.directSpecular += irradiance * specularBRDF * material.multiScatteringCompensation;
	vec3 halfDir = normalize( directLight.direction + geometryViewDir );
	float dotVH = saturate( dot( geometryViewDir, halfDir ) );
	vec3 F = F_Schlick( material.specularColor, material.specularF90, dotVH );
	#ifdef USE_RETROREFLECTION
		vec3 retroHalfDir = normalize( directLight.direction + retroViewDir );
		float dotRetroVH = saturate( dot( retroViewDir, retroHalfDir ) );
		vec3 retroF = F_Schlick( material.specularColor, material.specularF90, dotRetroVH );
		F = mix( F, retroF, saturate( material.retroreflectivity ) );
	#endif
	#ifdef USE_DIFFUSE_ROUGHNESS
		vec3 diffuseBRDF = BRDF_EON( directLight.direction, geometryViewDir, geometryNormal, material.diffuseColor, material.diffuseRoughness ) * ( 1.0 - material.metalness );
	#else
		vec3 diffuseBRDF = BRDF_Lambert( material.diffuseContribution );
	#endif
	reflectedLight.directDiffuse += irradiance * diffuseBRDF * ( 1.0 - F );
}
void RE_IndirectDiffuse_Physical( const in vec3 irradiance, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in PhysicalMaterial material, inout ReflectedLight reflectedLight ) {
	vec3 singleScattering = vec3( 0.0 );
	vec3 multiScattering = vec3( 0.0 );
	#ifdef USE_IRIDESCENCE
		computeMultiscatteringIridescence( material.dfg, material.specularColor, material.specularF90, material.iridescence, material.iridescenceF0Dielectric, singleScattering, multiScattering );
	#else
		computeMultiscattering( material.dfg, material.specularColor, material.specularF90, singleScattering, multiScattering );
	#endif
	#ifdef USE_DIFFUSE_ROUGHNESS
		float dotNV = saturate( dot( geometryNormal, geometryViewDir ) );
		vec3 diffuseAlbedo = EON_DirectionalAlbedo( material.diffuseColor, material.diffuseRoughness, dotNV ) * ( 1.0 - material.metalness );
		vec3 diffuse = irradiance * RECIPROCAL_PI * diffuseAlbedo * ( 1.0 - singleScattering - multiScattering );
	#else
		vec3 diffuse = irradiance * BRDF_Lambert( material.diffuseContribution ) * ( 1.0 - singleScattering - multiScattering );
	#endif
	#ifdef USE_SHEEN
		float sheenAlbedo = IBLSheenBRDF( geometryNormal, geometryViewDir, material.sheenRoughness );
		sheenSpecularIndirect += irradiance * material.sheenColor * sheenAlbedo * RECIPROCAL_PI;
		float sheenEnergyComp = 1.0 - max3( material.sheenColor ) * sheenAlbedo;
		diffuse *= sheenEnergyComp;
	#endif
	reflectedLight.indirectDiffuse += diffuse;
}
void RE_IndirectSpecular_Physical( const in vec3 radiance, const in vec3 irradiance, const in vec3 clearcoatRadiance, const in vec3 geometryPosition, const in vec3 geometryNormal, const in vec3 geometryViewDir, const in vec3 geometryClearcoatNormal, const in PhysicalMaterial material, inout ReflectedLight reflectedLight) {
	#ifdef USE_CLEARCOAT
		clearcoatSpecularIndirect += clearcoatRadiance * EnvironmentBRDF( geometryClearcoatNormal, geometryViewDir, material.clearcoatF0, material.clearcoatF90, material.clearcoatRoughness );
	#endif
	#ifdef USE_SHEEN
		sheenSpecularIndirect += irradiance * material.sheenColor * IBLSheenBRDF( geometryNormal, geometryViewDir, material.sheenRoughness ) * RECIPROCAL_PI;
 	#endif
	vec3 singleScatteringDielectric = vec3( 0.0 );
	vec3 multiScatteringDielectric = vec3( 0.0 );
	vec3 singleScatteringMetallic = vec3( 0.0 );
	vec3 multiScatteringMetallic = vec3( 0.0 );
	#ifdef USE_IRIDESCENCE
		computeMultiscatteringIridescence( material.dfg, material.specularColor, material.specularF90, material.iridescence, material.iridescenceF0Dielectric, singleScatteringDielectric, multiScatteringDielectric );
		computeMultiscatteringIridescence( material.dfg, material.diffuseColor, material.specularF90, material.iridescence, material.iridescenceF0Metallic, singleScatteringMetallic, multiScatteringMetallic );
	#else
		computeMultiscattering( material.dfg, material.specularColor, material.specularF90, singleScatteringDielectric, multiScatteringDielectric );
		computeMultiscattering( material.dfg, material.diffuseColor, material.specularF90, singleScatteringMetallic, multiScatteringMetallic );
	#endif
	vec3 singleScattering = mix( singleScatteringDielectric, singleScatteringMetallic, material.metalness );
	vec3 multiScattering = mix( multiScatteringDielectric, multiScatteringMetallic, material.metalness );
	vec3 totalScatteringDielectric = singleScatteringDielectric + multiScatteringDielectric;
	#ifdef USE_DIFFUSE_ROUGHNESS
		float dotNV = saturate( dot( geometryNormal, geometryViewDir ) );
		vec3 diffuse = EON_DirectionalAlbedo( material.diffuseColor, material.diffuseRoughness, dotNV ) * ( 1.0 - material.metalness ) * ( 1.0 - totalScatteringDielectric );
	#else
		vec3 diffuse = material.diffuseContribution * ( 1.0 - totalScatteringDielectric );
	#endif
	vec3 cosineWeightedIrradiance = irradiance * RECIPROCAL_PI;
	vec3 indirectSpecular = radiance * singleScattering;
	indirectSpecular += multiScattering * cosineWeightedIrradiance;
	vec3 indirectDiffuse = diffuse * cosineWeightedIrradiance;
	#ifdef USE_SHEEN
		float sheenAlbedo = IBLSheenBRDF( geometryNormal, geometryViewDir, material.sheenRoughness );
		float sheenEnergyComp = 1.0 - max3( material.sheenColor ) * sheenAlbedo;
		indirectSpecular *= sheenEnergyComp;
		indirectDiffuse *= sheenEnergyComp;
	#endif
	reflectedLight.indirectSpecular += indirectSpecular;
	reflectedLight.indirectDiffuse += indirectDiffuse;
}
#define RE_Direct				RE_Direct_Physical
#define RE_Direct_RectArea		RE_Direct_RectArea_Physical
#define RE_IndirectDiffuse		RE_IndirectDiffuse_Physical
#define RE_IndirectSpecular		RE_IndirectSpecular_Physical
float computeSpecularOcclusion( const in float dotNV, const in float ambientOcclusion, const in float roughness ) {
	return saturate( pow( dotNV + ambientOcclusion, exp2( - 16.0 * roughness - 1.0 ) ) - 1.0 + ambientOcclusion );
}`,cg=`
vec3 geometryPosition = - vViewPosition;
vec3 geometryNormal = normal;
vec3 geometryViewDir = ( isOrthographic ) ? vec3( 0, 0, 1 ) : normalize( vViewPosition );
vec3 geometryClearcoatNormal = vec3( 0.0 );
#ifdef USE_CLEARCOAT
	geometryClearcoatNormal = clearcoatNormal;
#endif
#ifdef USE_IRIDESCENCE
	float dotNVi = saturate( dot( normal, geometryViewDir ) );
	if ( material.iridescenceThickness == 0.0 ) {
		material.iridescence = 0.0;
	} else {
		material.iridescence = saturate( material.iridescence );
	}
	if ( material.iridescence > 0.0 ) {
		vec3 iridescenceFresnelDielectric = evalIridescence( 1.0, material.iridescenceIOR, dotNVi, material.iridescenceThickness, material.specularColor );
		vec3 iridescenceFresnelMetallic = evalIridescence( 1.0, material.iridescenceIOR, dotNVi, material.iridescenceThickness, material.diffuseColor );
		material.iridescenceFresnel = mix( iridescenceFresnelDielectric, iridescenceFresnelMetallic, material.metalness );
		material.iridescenceF0Dielectric = Schlick_to_F0( iridescenceFresnelDielectric, 1.0, dotNVi );
		material.iridescenceF0Metallic = Schlick_to_F0( iridescenceFresnelMetallic, 1.0, dotNVi );
	}
#endif
#ifdef STANDARD
	float dotNVms = saturate( dot( geometryNormal, geometryViewDir ) );
	material.dfg = texture2D( dfgLUT, vec2( material.roughness, dotNVms ) ).rg;
	#if ( NUM_SUN_LIGHTS > 0 || NUM_DIR_LIGHTS > 0 || NUM_POINT_LIGHTS > 0 || NUM_SPOT_LIGHTS > 0 )
		float EssMs = material.dfg.x + material.dfg.y;
		material.multiScatteringCompensation = 1.0 + material.specularColorBlended * ( 1.0 / EssMs - 1.0 );
	#endif
#endif
IncidentLight directLight;
#if ( NUM_POINT_LIGHTS > 0 ) && defined( RE_Direct )
	PointLight pointLight;
	#if defined( USE_SHADOWMAP ) && NUM_POINT_LIGHT_SHADOWS > 0
	PointLightShadow pointLightShadow;
	#endif
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_POINT_LIGHTS; i ++ ) {
		pointLight = pointLights[ i ];
		getPointLightInfo( pointLight, geometryPosition, directLight );
		#if defined( USE_SHADOWMAP ) && ( UNROLLED_LOOP_INDEX < NUM_POINT_LIGHT_SHADOWS ) && ( defined( SHADOWMAP_TYPE_PCF ) || defined( SHADOWMAP_TYPE_BASIC ) )
		pointLightShadow = pointLightShadows[ i ];
		directLight.color *= ( directLight.visible && receiveShadow ) ? getPointShadow( pointShadowMap[ i ], pointLightShadow.shadowMapSize, pointLightShadow.shadowIntensity, pointLightShadow.shadowBias, pointLightShadow.shadowRadius, vPointShadowCoord[ i ], pointLightShadow.shadowCameraNear, pointLightShadow.shadowCameraFar ) : 1.0;
		#endif
		RE_Direct( directLight, geometryPosition, geometryNormal, geometryViewDir, geometryClearcoatNormal, material, reflectedLight );
	}
	#pragma unroll_loop_end
#endif
#if ( NUM_SPOT_LIGHTS > 0 ) && defined( RE_Direct )
	SpotLight spotLight;
	vec4 spotColor;
	vec3 spotLightCoord;
	bool inSpotLightMap;
	#if defined( USE_SHADOWMAP ) && NUM_SPOT_LIGHT_SHADOWS > 0
	SpotLightShadow spotLightShadow;
	#endif
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_SPOT_LIGHTS; i ++ ) {
		spotLight = spotLights[ i ];
		getSpotLightInfo( spotLight, geometryPosition, directLight );
		#if ( UNROLLED_LOOP_INDEX < NUM_SPOT_LIGHT_SHADOWS_WITH_MAPS )
		#define SPOT_LIGHT_MAP_INDEX UNROLLED_LOOP_INDEX
		#elif ( UNROLLED_LOOP_INDEX < NUM_SPOT_LIGHT_SHADOWS )
		#define SPOT_LIGHT_MAP_INDEX NUM_SPOT_LIGHT_MAPS
		#else
		#define SPOT_LIGHT_MAP_INDEX ( UNROLLED_LOOP_INDEX - NUM_SPOT_LIGHT_SHADOWS + NUM_SPOT_LIGHT_SHADOWS_WITH_MAPS )
		#endif
		#if ( SPOT_LIGHT_MAP_INDEX < NUM_SPOT_LIGHT_MAPS )
			spotLightCoord = vSpotLightCoord[ i ].xyz / vSpotLightCoord[ i ].w;
			inSpotLightMap = all( lessThan( abs( spotLightCoord * 2. - 1. ), vec3( 1.0 ) ) );
			spotColor = texture2D( spotLightMap[ SPOT_LIGHT_MAP_INDEX ], spotLightCoord.xy );
			directLight.color = inSpotLightMap ? directLight.color * spotColor.rgb : directLight.color;
		#endif
		#undef SPOT_LIGHT_MAP_INDEX
		#if defined( USE_SHADOWMAP ) && ( UNROLLED_LOOP_INDEX < NUM_SPOT_LIGHT_SHADOWS )
		spotLightShadow = spotLightShadows[ i ];
		directLight.color *= ( directLight.visible && receiveShadow ) ? getShadow( spotShadowMap[ i ], spotLightShadow.shadowMapSize, spotLightShadow.shadowIntensity, spotLightShadow.shadowBias, spotLightShadow.shadowRadius, vSpotLightCoord[ i ] ) : 1.0;
		#endif
		RE_Direct( directLight, geometryPosition, geometryNormal, geometryViewDir, geometryClearcoatNormal, material, reflectedLight );
	}
	#pragma unroll_loop_end
#endif
#if ( NUM_SUN_LIGHTS > 0 ) && defined( RE_Direct )
	SunLight sunLight;
	#if defined( USE_SHADOWMAP ) && NUM_SUN_LIGHT_SHADOWS > 0
	SunLightShadow sunLightShadow;
	#endif
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_SUN_LIGHTS; i ++ ) {
		sunLight = sunLights[ i ];
		getSunLightInfo( sunLight, directLight );
		#if defined( USE_SHADOWMAP ) && ( UNROLLED_LOOP_INDEX < NUM_SUN_LIGHT_SHADOWS )
		sunLightShadow = sunLightShadows[ i ];
		directLight.color *= ( directLight.visible && receiveShadow ) ? getSunShadow( sunShadowMap[ i ], sunLightShadow, UNROLLED_LOOP_INDEX ) : 1.0;
		#endif
		RE_Direct( directLight, geometryPosition, geometryNormal, geometryViewDir, geometryClearcoatNormal, material, reflectedLight );
	}
	#pragma unroll_loop_end
#endif
#if ( NUM_DIR_LIGHTS > 0 ) && defined( RE_Direct )
	DirectionalLight directionalLight;
	#if defined( USE_SHADOWMAP ) && NUM_DIR_LIGHT_SHADOWS > 0
	DirectionalLightShadow directionalLightShadow;
	#endif
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_DIR_LIGHTS; i ++ ) {
		directionalLight = directionalLights[ i ];
		getDirectionalLightInfo( directionalLight, directLight );
		#if defined( USE_SHADOWMAP ) && ( UNROLLED_LOOP_INDEX < NUM_DIR_LIGHT_SHADOWS )
		directionalLightShadow = directionalLightShadows[ i ];
		directLight.color *= ( directLight.visible && receiveShadow ) ? getShadow( directionalShadowMap[ i ], directionalLightShadow.shadowMapSize, directionalLightShadow.shadowIntensity, directionalLightShadow.shadowBias, directionalLightShadow.shadowRadius, vDirectionalShadowCoord[ i ] ) : 1.0;
		#endif
		RE_Direct( directLight, geometryPosition, geometryNormal, geometryViewDir, geometryClearcoatNormal, material, reflectedLight );
	}
	#pragma unroll_loop_end
#endif
#if ( NUM_RECT_AREA_LIGHTS > 0 ) && defined( RE_Direct_RectArea )
	RectAreaLight rectAreaLight;
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_RECT_AREA_LIGHTS; i ++ ) {
		rectAreaLight = rectAreaLights[ i ];
		RE_Direct_RectArea( rectAreaLight, geometryPosition, geometryNormal, geometryViewDir, geometryClearcoatNormal, material, reflectedLight );
	}
	#pragma unroll_loop_end
#endif
#if defined( RE_IndirectDiffuse )
	vec3 iblIrradiance = vec3( 0.0 );
	vec3 irradiance = getAmbientLightIrradiance( ambientLightColor );
	#if defined( USE_LIGHT_PROBES )
		irradiance += getLightProbeIrradiance( lightProbe, geometryNormal );
	#endif
	#if ( NUM_HEMI_LIGHTS > 0 )
		#pragma unroll_loop_start
		for ( int i = 0; i < NUM_HEMI_LIGHTS; i ++ ) {
			irradiance += getHemisphereLightIrradiance( hemisphereLights[ i ], geometryNormal );
		}
		#pragma unroll_loop_end
	#endif
	#if NUM_LIGHT_PROBE_GRIDS > 0
		vec3 probeWorldPos = ( ( vec4( geometryPosition, 1.0 ) - viewMatrix[ 3 ] ) * viewMatrix ).xyz;
		vec3 probeWorldNormal = transformNormalByInverseViewMatrix( geometryNormal, viewMatrix );
		int probeGrid = - 1;
		#pragma unroll_loop_start
		for ( int i = 0; i < NUM_LIGHT_PROBE_GRIDS; i ++ ) {
			if ( isInsideLightProbeGrid( probeWorldPos, probeWorldNormal, probesMin[ i ], probesMax[ i ], probesResolution[ i ] ) ) probeGrid = UNROLLED_LOOP_INDEX;
		}
		#pragma unroll_loop_end
		#pragma unroll_loop_start
		for ( int i = 0; i < NUM_LIGHT_PROBE_GRIDS; i ++ ) {
			if ( probeGrid == UNROLLED_LOOP_INDEX ) irradiance += getLightProbeGridIrradiance( probesSH[ i ], probesMin[ i ], probesMax[ i ], probesResolution[ i ], probeWorldPos, probeWorldNormal );
		}
		#pragma unroll_loop_end
	#endif
#endif
#if defined( RE_IndirectSpecular )
	vec3 radiance = vec3( 0.0 );
	vec3 clearcoatRadiance = vec3( 0.0 );
#endif`,hg=`#if defined( RE_IndirectDiffuse )
	#ifdef USE_LIGHTMAP
		vec4 lightMapTexel = texture2D( lightMap, vLightMapUv );
		vec3 lightMapIrradiance = lightMapTexel.rgb * lightMapIntensity;
		irradiance += lightMapIrradiance;
	#endif
	#if defined( USE_ENVMAP ) && defined( ENVMAP_TYPE_PMREM )
		#if defined( STANDARD ) || defined( LAMBERT ) || defined( PHONG )
			iblIrradiance += getIBLIrradiance( geometryNormal );
		#endif
	#endif
#endif
#if defined( USE_ENVMAP ) && defined( RE_IndirectSpecular )
	#ifdef USE_ANISOTROPY
		vec3 iblRadiance = getIBLAnisotropyRadiance( geometryViewDir, geometryNormal, material.roughness, material.anisotropyB, material.anisotropy );
	#else
		vec3 iblRadiance = getIBLRadiance( geometryViewDir, geometryNormal, material.roughness );
	#endif
	#ifdef USE_RETROREFLECTION
		#ifdef USE_ANISOTROPY
			vec3 retroIBLRadiance = getIBLAnisotropyRetroRadiance( geometryViewDir, geometryNormal, material.roughness, material.anisotropyB, material.anisotropy );
		#else
			vec3 retroIBLRadiance = getIBLRetroRadiance( geometryViewDir, geometryNormal, material.roughness );
		#endif
		iblRadiance = mix( iblRadiance, retroIBLRadiance, saturate( material.retroreflectivity ) );
	#endif
	radiance += iblRadiance;
	#ifdef USE_CLEARCOAT
		clearcoatRadiance += getIBLRadiance( geometryViewDir, geometryClearcoatNormal, material.clearcoatRoughness );
	#endif
#endif`,ug=`#if defined( RE_IndirectDiffuse )
	#if defined( LAMBERT ) || defined( PHONG )
		irradiance += iblIrradiance;
	#endif
	RE_IndirectDiffuse( irradiance, geometryPosition, geometryNormal, geometryViewDir, geometryClearcoatNormal, material, reflectedLight );
#endif
#if defined( RE_IndirectSpecular )
	RE_IndirectSpecular( radiance, iblIrradiance, clearcoatRadiance, geometryPosition, geometryNormal, geometryViewDir, geometryClearcoatNormal, material, reflectedLight );
#endif`,dg=`#if NUM_LIGHT_PROBE_GRIDS > 0
uniform highp sampler3D probesSH[ NUM_LIGHT_PROBE_GRIDS ];
uniform vec3 probesMin[ NUM_LIGHT_PROBE_GRIDS ];
uniform vec3 probesMax[ NUM_LIGHT_PROBE_GRIDS ];
uniform vec3 probesResolution[ NUM_LIGHT_PROBE_GRIDS ];
bool isInsideLightProbeGrid( vec3 worldPos, vec3 worldNormal, vec3 probesMin, vec3 probesMax, vec3 probesResolution ) {
	vec3 spacing = ( probesMax - probesMin ) / probesResolution;
	vec3 samplePos = worldPos + worldNormal * spacing * 0.5;
	vec3 margin = spacing * 0.01;
	return all( greaterThanEqual( samplePos, probesMin - margin ) ) && all( lessThanEqual( samplePos, probesMax + margin ) );
}
vec3 getLightProbeGridIrradiance( highp sampler3D probesSH, vec3 probesMin, vec3 probesMax, vec3 probesResolution, vec3 worldPos, vec3 worldNormal ) {
	vec3 res = probesResolution;
	vec3 gridRange = probesMax - probesMin;
	vec3 probeSpacing = gridRange / res;
	vec3 samplePos = worldPos + worldNormal * probeSpacing * 0.5;
	vec3 uvw = clamp( ( samplePos - probesMin ) / gridRange, 0.5 / res, 1.0 - 0.5 / res );
	float nz          = res.z;
	float paddedSlices = nz + 2.0;
	float atlasDepth  = 7.0 * paddedSlices;
	float uvZBase     = uvw.z * nz + 1.0;
	vec4 s0 = texture( probesSH, vec3( uvw.xy, ( uvZBase                       ) / atlasDepth ) );
	vec4 s1 = texture( probesSH, vec3( uvw.xy, ( uvZBase +       paddedSlices   ) / atlasDepth ) );
	vec4 s2 = texture( probesSH, vec3( uvw.xy, ( uvZBase + 2.0 * paddedSlices   ) / atlasDepth ) );
	vec4 s3 = texture( probesSH, vec3( uvw.xy, ( uvZBase + 3.0 * paddedSlices   ) / atlasDepth ) );
	vec4 s4 = texture( probesSH, vec3( uvw.xy, ( uvZBase + 4.0 * paddedSlices   ) / atlasDepth ) );
	vec4 s5 = texture( probesSH, vec3( uvw.xy, ( uvZBase + 5.0 * paddedSlices   ) / atlasDepth ) );
	vec4 s6 = texture( probesSH, vec3( uvw.xy, ( uvZBase + 6.0 * paddedSlices   ) / atlasDepth ) );
	vec3 c0 = s0.xyz;
	vec3 c1 = vec3( s0.w, s1.xy );
	vec3 c2 = vec3( s1.zw, s2.x );
	vec3 c3 = s2.yzw;
	vec3 c4 = s3.xyz;
	vec3 c5 = vec3( s3.w, s4.xy );
	vec3 c6 = vec3( s4.zw, s5.x );
	vec3 c7 = s5.yzw;
	vec3 c8 = s6.xyz;
	float x = worldNormal.x, y = worldNormal.y, z = worldNormal.z;
	vec3 result = c0 * 0.886227;
	result += c1 * 2.0 * 0.511664 * y;
	result += c2 * 2.0 * 0.511664 * z;
	result += c3 * 2.0 * 0.511664 * x;
	result += c4 * 2.0 * 0.429043 * x * y;
	result += c5 * 2.0 * 0.429043 * y * z;
	result += c6 * ( 0.743125 * z * z - 0.247708 );
	result += c7 * 2.0 * 0.429043 * x * z;
	result += c8 * 0.429043 * ( x * x - y * y );
	return max( result, vec3( 0.0 ) );
}
#endif`,fg=`#if defined( USE_LOGARITHMIC_DEPTH_BUFFER )
	gl_FragDepth = vIsPerspective == 0.0 ? gl_FragCoord.z : log2( vFragDepth ) * logDepthBufFC * 0.5;
#endif`,pg=`#if defined( USE_LOGARITHMIC_DEPTH_BUFFER )
	uniform float logDepthBufFC;
	varying float vFragDepth;
	varying float vIsPerspective;
#endif`,mg=`#ifdef USE_LOGARITHMIC_DEPTH_BUFFER
	varying float vFragDepth;
	varying float vIsPerspective;
#endif`,gg=`#ifdef USE_LOGARITHMIC_DEPTH_BUFFER
	vFragDepth = 1.0 + gl_Position.w;
	vIsPerspective = float( isPerspectiveMatrix( projectionMatrix ) );
#endif`,_g=`#ifdef USE_MAP
	vec4 sampledDiffuseColor = texture2D( map, vMapUv );
	#ifdef DECODE_VIDEO_TEXTURE
		sampledDiffuseColor = sRGBTransferEOTF( sampledDiffuseColor );
	#endif
	diffuseColor *= sampledDiffuseColor;
#endif`,xg=`#ifdef USE_MAP
	uniform sampler2D map;
#endif`,vg=`#if defined( USE_MAP ) || defined( USE_ALPHAMAP )
	#if defined( USE_POINTS_UV )
		vec2 uv = vUv;
	#else
		vec2 uv = ( uvTransform * vec3( gl_PointCoord.x, 1.0 - gl_PointCoord.y, 1 ) ).xy;
	#endif
#endif
#ifdef USE_MAP
	diffuseColor *= texture2D( map, uv );
#endif
#ifdef USE_ALPHAMAP
	diffuseColor.a *= texture2D( alphaMap, uv ).g;
#endif`,yg=`#if defined( USE_POINTS_UV )
	varying vec2 vUv;
#else
	#if defined( USE_MAP ) || defined( USE_ALPHAMAP )
		uniform mat3 uvTransform;
	#endif
#endif
#ifdef USE_MAP
	uniform sampler2D map;
#endif
#ifdef USE_ALPHAMAP
	uniform sampler2D alphaMap;
#endif`,Mg=`float metalnessFactor = metalness;
#ifdef USE_METALNESSMAP
	vec4 texelMetalness = texture2D( metalnessMap, vMetalnessMapUv );
	metalnessFactor *= texelMetalness.b;
#endif`,Sg=`#ifdef USE_METALNESSMAP
	uniform sampler2D metalnessMap;
#endif`,bg=`#ifdef USE_INSTANCING_MORPH
	float morphTargetInfluences[ MORPHTARGETS_COUNT ];
	float morphTargetBaseInfluence = texelFetch( morphTexture, ivec2( 0, gl_InstanceID ), 0 ).r;
	for ( int i = 0; i < MORPHTARGETS_COUNT; i ++ ) {
		morphTargetInfluences[i] =  texelFetch( morphTexture, ivec2( i + 1, gl_InstanceID ), 0 ).r;
	}
#endif`,Eg=`#if defined( USE_MORPHCOLORS )
	#if defined( USE_COLOR_ALPHA )
		vColor *= morphTargetBaseInfluence;
	#elif defined( USE_COLOR )
		vColor.rgb *= morphTargetBaseInfluence;
	#endif
	for ( int i = 0; i < MORPHTARGETS_COUNT; i ++ ) {
		#if defined( USE_COLOR_ALPHA )
			if ( morphTargetInfluences[ i ] != 0.0 ) vColor += getMorph( gl_VertexID, i, 2 ) * morphTargetInfluences[ i ];
		#elif defined( USE_COLOR )
			if ( morphTargetInfluences[ i ] != 0.0 ) vColor.rgb += getMorph( gl_VertexID, i, 2 ).rgb * morphTargetInfluences[ i ];
		#endif
	}
#endif`,Tg=`#ifdef USE_MORPHNORMALS
	objectNormal *= morphTargetBaseInfluence;
	for ( int i = 0; i < MORPHTARGETS_COUNT; i ++ ) {
		if ( morphTargetInfluences[ i ] != 0.0 ) objectNormal += getMorph( gl_VertexID, i, 1 ).xyz * morphTargetInfluences[ i ];
	}
#endif`,wg=`#ifdef USE_MORPHTARGETS
	#ifndef USE_INSTANCING_MORPH
		uniform float morphTargetBaseInfluence;
		uniform float morphTargetInfluences[ MORPHTARGETS_COUNT ];
	#endif
	uniform sampler2DArray morphTargetsTexture;
	uniform ivec2 morphTargetsTextureSize;
	vec4 getMorph( const in int vertexIndex, const in int morphTargetIndex, const in int offset ) {
		int texelIndex = vertexIndex * MORPHTARGETS_TEXTURE_STRIDE + offset;
		int y = texelIndex / morphTargetsTextureSize.x;
		int x = texelIndex - y * morphTargetsTextureSize.x;
		ivec3 morphUV = ivec3( x, y, morphTargetIndex );
		return texelFetch( morphTargetsTexture, morphUV, 0 );
	}
#endif`,Ag=`#ifdef USE_MORPHTARGETS
	transformed *= morphTargetBaseInfluence;
	for ( int i = 0; i < MORPHTARGETS_COUNT; i ++ ) {
		if ( morphTargetInfluences[ i ] != 0.0 ) transformed += getMorph( gl_VertexID, i, 0 ).xyz * morphTargetInfluences[ i ];
	}
#endif`,Rg=`float faceDirection = gl_FrontFacing ? 1.0 : - 1.0;
#ifdef FLAT_SHADED
	vec3 fdx = dFdx( vViewPosition );
	vec3 fdy = dFdy( vViewPosition );
	vec3 normal = normalize( cross( fdx, fdy ) );
#else
	vec3 normal = normalize( vNormal );
	#ifdef DOUBLE_SIDED
		normal *= faceDirection;
	#endif
#endif
#if defined( USE_NORMALMAP_TANGENTSPACE ) || defined( USE_CLEARCOAT_NORMALMAP ) || defined( USE_ANISOTROPY )
	#ifdef USE_TANGENT
		mat3 tbn = mat3( normalize( vTangent ), normalize( vBitangent ), normal );
	#else
		mat3 tbn = getTangentFrame( - vViewPosition, normal,
		#if defined( USE_NORMALMAP )
			vNormalMapUv
		#elif defined( USE_CLEARCOAT_NORMALMAP )
			vClearcoatNormalMapUv
		#else
			vUv
		#endif
		);
	#endif
	#ifdef DOUBLE_SIDED
		tbn[0] *= faceDirection;
		tbn[1] *= faceDirection;
	#endif
#endif
#ifdef USE_CLEARCOAT_NORMALMAP
	#ifdef USE_TANGENT
		mat3 tbn2 = mat3( normalize( vTangent ), normalize( vBitangent ), normal );
	#else
		mat3 tbn2 = getTangentFrame( - vViewPosition, normal, vClearcoatNormalMapUv );
	#endif
	#ifdef DOUBLE_SIDED
		tbn2[0] *= faceDirection;
		tbn2[1] *= faceDirection;
	#endif
#endif
vec3 nonPerturbedNormal = normal;`,Cg=`#ifdef USE_NORMALMAP_OBJECTSPACE
	normal = texture2D( normalMap, vNormalMapUv ).xyz * 2.0 - 1.0;
	#ifdef FLIP_SIDED
		normal = - normal;
	#endif
	#ifdef DOUBLE_SIDED
		normal = normal * faceDirection;
	#endif
	normal = normalize( normalMatrix * normal );
#elif defined( USE_NORMALMAP_TANGENTSPACE )
	vec3 mapN = texture2D( normalMap, vNormalMapUv ).xyz * 2.0 - 1.0;
	#if defined( USE_PACKED_NORMALMAP )
		mapN = vec3( mapN.xy, sqrt( saturate( 1.0 - dot( mapN.xy, mapN.xy ) ) ) );
	#endif
	mapN.xy *= normalScale;
	normal = normalize( tbn * mapN );
#elif defined( USE_BUMPMAP )
	normal = perturbNormalArb( - vViewPosition, normal, dHdxy_fwd(), faceDirection );
#endif`,Ig=`#ifndef FLAT_SHADED
	varying vec3 vNormal;
	#ifdef USE_TANGENT
		varying vec3 vTangent;
		varying vec3 vBitangent;
	#endif
#endif`,Pg=`#ifndef FLAT_SHADED
	varying vec3 vNormal;
	#ifdef USE_TANGENT
		varying vec3 vTangent;
		varying vec3 vBitangent;
	#endif
#endif`,Lg=`#ifndef FLAT_SHADED
	vNormal = normalize( transformedNormal );
	#ifdef USE_TANGENT
		vTangent = normalize( transformedTangent );
		vBitangent = normalize( cross( vNormal, vTangent ) * tangent.w );
		#ifdef FLIP_SIDED
			vBitangent = - vBitangent;
		#endif
	#endif
#endif`,Ng=`#ifdef USE_NORMALMAP
	uniform sampler2D normalMap;
	uniform vec2 normalScale;
#endif
#ifdef USE_NORMALMAP_OBJECTSPACE
	uniform mat3 normalMatrix;
#endif
#if ! defined ( USE_TANGENT ) && ( defined ( USE_NORMALMAP_TANGENTSPACE ) || defined ( USE_CLEARCOAT_NORMALMAP ) || defined( USE_ANISOTROPY ) )
	mat3 getTangentFrame( vec3 eye_pos, vec3 surf_norm, vec2 uv ) {
		vec3 q0 = dFdx( eye_pos.xyz );
		vec3 q1 = dFdy( eye_pos.xyz );
		vec2 st0 = dFdx( uv.st );
		vec2 st1 = dFdy( uv.st );
		vec3 N = surf_norm;
		vec3 q1perp = cross( q1, N );
		vec3 q0perp = cross( N, q0 );
		vec3 T = q1perp * st0.x + q0perp * st1.x;
		vec3 B = q1perp * st0.y + q0perp * st1.y;
		float det = max( dot( T, T ), dot( B, B ) );
		float scale = ( det == 0.0 ) ? 0.0 : inversesqrt( det );
		return mat3( T * scale, B * scale, N );
	}
#endif`,Dg=`#ifdef USE_CLEARCOAT
	vec3 clearcoatNormal = nonPerturbedNormal;
#endif`,Ug=`#ifdef USE_CLEARCOAT_NORMALMAP
	vec3 clearcoatMapN = texture2D( clearcoatNormalMap, vClearcoatNormalMapUv ).xyz * 2.0 - 1.0;
	clearcoatMapN.xy *= clearcoatNormalScale;
	clearcoatNormal = normalize( tbn2 * clearcoatMapN );
#endif`,Fg=`#ifdef USE_CLEARCOATMAP
	uniform sampler2D clearcoatMap;
#endif
#ifdef USE_CLEARCOAT_NORMALMAP
	uniform sampler2D clearcoatNormalMap;
	uniform vec2 clearcoatNormalScale;
#endif
#ifdef USE_CLEARCOAT_ROUGHNESSMAP
	uniform sampler2D clearcoatRoughnessMap;
#endif`,Og=`#ifdef USE_IRIDESCENCEMAP
	uniform sampler2D iridescenceMap;
#endif
#ifdef USE_IRIDESCENCE_THICKNESSMAP
	uniform sampler2D iridescenceThicknessMap;
#endif`,Bg=`#ifdef OPAQUE
diffuseColor.a = 1.0;
#endif
#ifdef USE_TRANSMISSION
diffuseColor.a *= material.transmissionAlpha;
#endif
gl_FragColor = vec4( outgoingLight, diffuseColor.a );`,zg=`vec3 packNormalToRGB( const in vec3 normal ) {
	return normalize( normal ) * 0.5 + 0.5;
}
vec3 unpackRGBToNormal( const in vec3 rgb ) {
	return 2.0 * rgb.xyz - 1.0;
}
const float PackUpscale = 256. / 255.;const float UnpackDownscale = 255. / 256.;const float ShiftRight8 = 1. / 256.;
const float Inv255 = 1. / 255.;
const vec4 PackFactors = vec4( 1.0, 256.0, 256.0 * 256.0, 256.0 * 256.0 * 256.0 );
const vec2 UnpackFactors2 = vec2( UnpackDownscale, 1.0 / PackFactors.g );
const vec3 UnpackFactors3 = vec3( UnpackDownscale / PackFactors.rg, 1.0 / PackFactors.b );
const vec4 UnpackFactors4 = vec4( UnpackDownscale / PackFactors.rgb, 1.0 / PackFactors.a );
vec4 packDepthToRGBA( const in float v ) {
	if( v <= 0.0 )
		return vec4( 0., 0., 0., 0. );
	if( v >= 1.0 )
		return vec4( 1., 1., 1., 1. );
	float vuf;
	float af = modf( v * PackFactors.a, vuf );
	float bf = modf( vuf * ShiftRight8, vuf );
	float gf = modf( vuf * ShiftRight8, vuf );
	return vec4( vuf * Inv255, gf * PackUpscale, bf * PackUpscale, af );
}
vec3 packDepthToRGB( const in float v ) {
	if( v <= 0.0 )
		return vec3( 0., 0., 0. );
	if( v >= 1.0 )
		return vec3( 1., 1., 1. );
	float vuf;
	float bf = modf( v * PackFactors.b, vuf );
	float gf = modf( vuf * ShiftRight8, vuf );
	return vec3( vuf * Inv255, gf * PackUpscale, bf );
}
vec2 packDepthToRG( const in float v ) {
	if( v <= 0.0 )
		return vec2( 0., 0. );
	if( v >= 1.0 )
		return vec2( 1., 1. );
	float vuf;
	float gf = modf( v * 256., vuf );
	return vec2( vuf * Inv255, gf );
}
float unpackRGBAToDepth( const in vec4 v ) {
	return dot( v, UnpackFactors4 );
}
float unpackRGBToDepth( const in vec3 v ) {
	return dot( v, UnpackFactors3 );
}
float unpackRGToDepth( const in vec2 v ) {
	return v.r * UnpackFactors2.r + v.g * UnpackFactors2.g;
}
vec4 pack2HalfToRGBA( const in vec2 v ) {
	vec4 r = vec4( v.x, fract( v.x * 255.0 ), v.y, fract( v.y * 255.0 ) );
	return vec4( r.x - r.y / 255.0, r.y, r.z - r.w / 255.0, r.w );
}
vec2 unpackRGBATo2Half( const in vec4 v ) {
	return vec2( v.x + ( v.y / 255.0 ), v.z + ( v.w / 255.0 ) );
}
float viewZToOrthographicDepth( const in float viewZ, const in float near, const in float far ) {
	return ( viewZ + near ) / ( near - far );
}
float orthographicDepthToViewZ( const in float depth, const in float near, const in float far ) {
	#ifdef USE_REVERSED_DEPTH_BUFFER
	
		return depth * ( far - near ) - far;
	#else
		return depth * ( near - far ) - near;
	#endif
}
float viewZToPerspectiveDepth( const in float viewZ, const in float near, const in float far ) {
	return ( ( near + viewZ ) * far ) / ( ( far - near ) * viewZ );
}
float perspectiveDepthToViewZ( const in float depth, const in float near, const in float far ) {
	
	#ifdef USE_REVERSED_DEPTH_BUFFER
		return ( near * far ) / ( ( near - far ) * depth - near );
	#else
		return ( near * far ) / ( ( far - near ) * depth - far );
	#endif
}`,kg=`#ifdef PREMULTIPLIED_ALPHA
	gl_FragColor.rgb *= gl_FragColor.a;
#endif`,Gg=`vec4 mvPosition = vec4( transformed, 1.0 );
#ifdef USE_BATCHING
	mvPosition = batchingMatrix * mvPosition;
#endif
#ifdef USE_INSTANCING
	mvPosition = instanceMatrix * mvPosition;
#endif
mvPosition = modelViewMatrix * mvPosition;
gl_Position = projectionMatrix * mvPosition;`,Hg=`#ifdef DITHERING
	gl_FragColor.rgb = dithering( gl_FragColor.rgb );
#endif`,Vg=`#ifdef DITHERING
	vec3 dithering( vec3 color ) {
		float grid_position = rand( gl_FragCoord.xy );
		vec3 dither_shift_RGB = vec3( 0.25 / 255.0, -0.25 / 255.0, 0.25 / 255.0 );
		dither_shift_RGB = mix( 2.0 * dither_shift_RGB, -2.0 * dither_shift_RGB, grid_position );
		return color + dither_shift_RGB;
	}
#endif`,Wg=`float roughnessFactor = roughness;
#ifdef USE_ROUGHNESSMAP
	vec4 texelRoughness = texture2D( roughnessMap, vRoughnessMapUv );
	roughnessFactor *= texelRoughness.g;
#endif`,Xg=`#ifdef USE_ROUGHNESSMAP
	uniform sampler2D roughnessMap;
#endif`,qg=`#if NUM_SPOT_LIGHT_COORDS > 0
	varying vec4 vSpotLightCoord[ NUM_SPOT_LIGHT_COORDS ];
#endif
#if NUM_SPOT_LIGHT_MAPS > 0
	uniform sampler2D spotLightMap[ NUM_SPOT_LIGHT_MAPS ];
#endif
#ifdef USE_SHADOWMAP
	#if NUM_SUN_LIGHT_SHADOWS > 0
		#define SUN_LIGHT_CASCADES 2
		#if defined( SHADOWMAP_TYPE_PCF )
			uniform sampler2DShadow sunShadowMap[ NUM_SUN_LIGHT_SHADOWS ];
		#else
			uniform sampler2D sunShadowMap[ NUM_SUN_LIGHT_SHADOWS ];
		#endif
		uniform mat4 sunShadowMatrix[ NUM_SUN_LIGHT_SHADOWS * SUN_LIGHT_CASCADES ];
		uniform vec4 sunShadowCascade[ NUM_SUN_LIGHT_SHADOWS * SUN_LIGHT_CASCADES ];
		varying vec4 vSunShadowWorldPosition;
		varying vec3 vSunShadowWorldNormal;
		struct SunLightShadow {
			float shadowIntensity;
			float shadowBias;
			float shadowNormalBias;
			float shadowRadius;
			vec2 shadowMapSize;
		};
		uniform SunLightShadow sunLightShadows[ NUM_SUN_LIGHT_SHADOWS ];
	#endif
	#if NUM_DIR_LIGHT_SHADOWS > 0
		#if defined( SHADOWMAP_TYPE_PCF )
			uniform sampler2DShadow directionalShadowMap[ NUM_DIR_LIGHT_SHADOWS ];
		#else
			uniform sampler2D directionalShadowMap[ NUM_DIR_LIGHT_SHADOWS ];
		#endif
		varying vec4 vDirectionalShadowCoord[ NUM_DIR_LIGHT_SHADOWS ];
		struct DirectionalLightShadow {
			float shadowIntensity;
			float shadowBias;
			float shadowNormalBias;
			float shadowRadius;
			vec2 shadowMapSize;
		};
		uniform DirectionalLightShadow directionalLightShadows[ NUM_DIR_LIGHT_SHADOWS ];
	#endif
	#if NUM_SPOT_LIGHT_SHADOWS > 0
		#if defined( SHADOWMAP_TYPE_PCF )
			uniform sampler2DShadow spotShadowMap[ NUM_SPOT_LIGHT_SHADOWS ];
		#else
			uniform sampler2D spotShadowMap[ NUM_SPOT_LIGHT_SHADOWS ];
		#endif
		struct SpotLightShadow {
			float shadowIntensity;
			float shadowBias;
			float shadowNormalBias;
			float shadowRadius;
			vec2 shadowMapSize;
		};
		uniform SpotLightShadow spotLightShadows[ NUM_SPOT_LIGHT_SHADOWS ];
	#endif
	#if NUM_POINT_LIGHT_SHADOWS > 0
		#if defined( SHADOWMAP_TYPE_PCF )
			uniform samplerCubeShadow pointShadowMap[ NUM_POINT_LIGHT_SHADOWS ];
		#elif defined( SHADOWMAP_TYPE_BASIC )
			uniform samplerCube pointShadowMap[ NUM_POINT_LIGHT_SHADOWS ];
		#endif
		varying vec4 vPointShadowCoord[ NUM_POINT_LIGHT_SHADOWS ];
		struct PointLightShadow {
			float shadowIntensity;
			float shadowBias;
			float shadowNormalBias;
			float shadowRadius;
			vec2 shadowMapSize;
			float shadowCameraNear;
			float shadowCameraFar;
		};
		uniform PointLightShadow pointLightShadows[ NUM_POINT_LIGHT_SHADOWS ];
	#endif
	#if defined( SHADOWMAP_TYPE_PCF )
		float interleavedGradientNoise( vec2 position ) {
			return fract( 52.9829189 * fract( dot( position, vec2( 0.06711056, 0.00583715 ) ) ) );
		}
		vec2 vogelDiskSample( int sampleIndex, int samplesCount, float phi ) {
			const float goldenAngle = 2.399963229728653;
			float r = sqrt( ( float( sampleIndex ) + 0.5 ) / float( samplesCount ) );
			float theta = float( sampleIndex ) * goldenAngle + phi;
			return vec2( cos( theta ), sin( theta ) ) * r;
		}
	#endif
	#if defined( SHADOWMAP_TYPE_PCF )
		float getShadow( sampler2DShadow shadowMap, vec2 shadowMapSize, float shadowIntensity, float shadowBias, float shadowRadius, vec4 shadowCoord ) {
			float shadow = 1.0;
			shadowCoord.xyz /= shadowCoord.w;
			#ifdef USE_REVERSED_DEPTH_BUFFER
				shadowCoord.z -= shadowBias;
			#else
				shadowCoord.z += shadowBias;
			#endif
			bool inFrustum = shadowCoord.x >= 0.0 && shadowCoord.x <= 1.0 && shadowCoord.y >= 0.0 && shadowCoord.y <= 1.0;
			bool frustumTest = inFrustum && shadowCoord.z <= 1.0;
			if ( frustumTest ) {
				vec2 texelSize = vec2( 1.0 ) / shadowMapSize;
				vec2 radius = shadowRadius * texelSize;
				float phi = interleavedGradientNoise( gl_FragCoord.xy ) * PI2;
				shadow = (
					texture( shadowMap, vec3( shadowCoord.xy + vogelDiskSample( 0, 5, phi ) * radius, shadowCoord.z ) ) +
					texture( shadowMap, vec3( shadowCoord.xy + vogelDiskSample( 1, 5, phi ) * radius, shadowCoord.z ) ) +
					texture( shadowMap, vec3( shadowCoord.xy + vogelDiskSample( 2, 5, phi ) * radius, shadowCoord.z ) ) +
					texture( shadowMap, vec3( shadowCoord.xy + vogelDiskSample( 3, 5, phi ) * radius, shadowCoord.z ) ) +
					texture( shadowMap, vec3( shadowCoord.xy + vogelDiskSample( 4, 5, phi ) * radius, shadowCoord.z ) )
				) * 0.2;
			}
			return mix( 1.0, shadow, shadowIntensity );
		}
	#elif defined( SHADOWMAP_TYPE_VSM )
		float getShadow( sampler2D shadowMap, vec2 shadowMapSize, float shadowIntensity, float shadowBias, float shadowRadius, vec4 shadowCoord ) {
			float shadow = 1.0;
			shadowCoord.xyz /= shadowCoord.w;
			#ifdef USE_REVERSED_DEPTH_BUFFER
				shadowCoord.z -= shadowBias;
			#else
				shadowCoord.z += shadowBias;
			#endif
			bool inFrustum = shadowCoord.x >= 0.0 && shadowCoord.x <= 1.0 && shadowCoord.y >= 0.0 && shadowCoord.y <= 1.0;
			bool frustumTest = inFrustum && shadowCoord.z <= 1.0;
			if ( frustumTest ) {
				vec2 distribution = texture2D( shadowMap, shadowCoord.xy ).rg;
				float mean = distribution.x;
				float variance = distribution.y * distribution.y;
				#ifdef USE_REVERSED_DEPTH_BUFFER
					float hard_shadow = step( mean, shadowCoord.z );
				#else
					float hard_shadow = step( shadowCoord.z, mean );
				#endif
				
				if ( hard_shadow == 1.0 ) {
					shadow = 1.0;
				} else {
					variance = max( variance, 0.0000001 );
					float d = shadowCoord.z - mean;
					float p_max = variance / ( variance + d * d );
					p_max = clamp( ( p_max - 0.3 ) / 0.65, 0.0, 1.0 );
					shadow = max( hard_shadow, p_max );
				}
			}
			return mix( 1.0, shadow, shadowIntensity );
		}
	#else
		float getShadow( sampler2D shadowMap, vec2 shadowMapSize, float shadowIntensity, float shadowBias, float shadowRadius, vec4 shadowCoord ) {
			float shadow = 1.0;
			shadowCoord.xyz /= shadowCoord.w;
			#ifdef USE_REVERSED_DEPTH_BUFFER
				shadowCoord.z -= shadowBias;
			#else
				shadowCoord.z += shadowBias;
			#endif
			bool inFrustum = shadowCoord.x >= 0.0 && shadowCoord.x <= 1.0 && shadowCoord.y >= 0.0 && shadowCoord.y <= 1.0;
			bool frustumTest = inFrustum && shadowCoord.z <= 1.0;
			if ( frustumTest ) {
				float depth = texture2D( shadowMap, shadowCoord.xy ).r;
				#ifdef USE_REVERSED_DEPTH_BUFFER
					shadow = step( depth, shadowCoord.z );
				#else
					shadow = step( shadowCoord.z, depth );
				#endif
			}
			return mix( 1.0, shadow, shadowIntensity );
		}
	#endif
	#if NUM_SUN_LIGHT_SHADOWS > 0
		float getSunShadow(
			#if defined( SHADOWMAP_TYPE_PCF )
				sampler2DShadow shadowMap,
			#else
				sampler2D shadowMap,
			#endif
			SunLightShadow sunLightShadow,
			int shadowIndex
		) {
			vec4 shadowWorldPosition = vec4( vSunShadowWorldPosition.xyz + vSunShadowWorldNormal * sunLightShadow.shadowNormalBias, 1.0 );
			float viewDepth = vSunShadowWorldPosition.w;
			int cascadeOffset = shadowIndex * SUN_LIGHT_CASCADES;
			float shadow = 1.0;
			for ( int i = SUN_LIGHT_CASCADES - 1; i >= 0; i -- ) {
				vec4 cascade = sunShadowCascade[ cascadeOffset + i ];
				if ( viewDepth >= cascade.x && viewDepth < cascade.y ) {
					float cascadeShadow = getShadow(
						shadowMap,
						sunLightShadow.shadowMapSize,
						sunLightShadow.shadowIntensity,
						sunLightShadow.shadowBias,
						sunLightShadow.shadowRadius,
						sunShadowMatrix[ cascadeOffset + i ] * shadowWorldPosition
					);
					shadow = mix( cascadeShadow, shadow, smoothstep( cascade.z, cascade.y, viewDepth ) );
				}
			}
			return shadow;
		}
	#endif
	#if NUM_POINT_LIGHT_SHADOWS > 0
	#if defined( SHADOWMAP_TYPE_PCF )
	float getPointShadow( samplerCubeShadow shadowMap, vec2 shadowMapSize, float shadowIntensity, float shadowBias, float shadowRadius, vec4 shadowCoord, float shadowCameraNear, float shadowCameraFar ) {
		float shadow = 1.0;
		vec3 lightToPosition = shadowCoord.xyz;
		vec3 bd3D = normalize( lightToPosition );
		vec3 absVec = abs( lightToPosition );
		float viewSpaceZ = max( max( absVec.x, absVec.y ), absVec.z );
		if ( viewSpaceZ - shadowCameraFar <= 0.0 && viewSpaceZ - shadowCameraNear >= 0.0 ) {
			float lightDistance = length( lightToPosition );
			float depthRange = shadowCameraFar - shadowCameraNear;
			#ifdef USE_REVERSED_DEPTH_BUFFER
				float depthA = - shadowCameraNear / depthRange - shadowBias;
				float depthB = shadowCameraNear * shadowCameraFar / ( depthRange * lightDistance );
			#else
				float depthA = shadowCameraFar / depthRange + shadowBias;
				float depthB = - shadowCameraNear * shadowCameraFar / ( depthRange * lightDistance );
			#endif
			float texelSize = shadowRadius / shadowMapSize.x;
			vec3 absDir = abs( bd3D );
			vec3 tangent = absDir.x > absDir.z ? vec3( 0.0, 1.0, 0.0 ) : vec3( 1.0, 0.0, 0.0 );
			tangent = normalize( cross( bd3D, tangent ) );
			vec3 bitangent = cross( bd3D, tangent );
			float phi = interleavedGradientNoise( gl_FragCoord.xy ) * PI2;
			shadow = 0.0;
			for ( int i = 0; i < 5; i ++ ) {
				vec2 offset = vogelDiskSample( i, 5, phi );
				vec3 direction = bd3D + ( tangent * offset.x + bitangent * offset.y ) * texelSize;
				vec3 absDirection = abs( direction );
				float dp = depthA + depthB / max( max( absDirection.x, absDirection.y ), absDirection.z );
				shadow += texture( shadowMap, vec4( direction, dp ) );
			}
			shadow *= 0.2;
		}
		return mix( 1.0, shadow, shadowIntensity );
	}
	#elif defined( SHADOWMAP_TYPE_BASIC )
	float getPointShadow( samplerCube shadowMap, vec2 shadowMapSize, float shadowIntensity, float shadowBias, float shadowRadius, vec4 shadowCoord, float shadowCameraNear, float shadowCameraFar ) {
		float shadow = 1.0;
		vec3 lightToPosition = shadowCoord.xyz;
		vec3 absVec = abs( lightToPosition );
		float viewSpaceZ = max( max( absVec.x, absVec.y ), absVec.z );
		if ( viewSpaceZ - shadowCameraFar <= 0.0 && viewSpaceZ - shadowCameraNear >= 0.0 ) {
			float dp = ( shadowCameraFar * ( viewSpaceZ - shadowCameraNear ) ) / ( viewSpaceZ * ( shadowCameraFar - shadowCameraNear ) );
			dp += shadowBias;
			vec3 bd3D = normalize( lightToPosition );
			float depth = textureCube( shadowMap, bd3D ).r;
			#ifdef USE_REVERSED_DEPTH_BUFFER
				depth = 1.0 - depth;
			#endif
			shadow = step( dp, depth );
		}
		return mix( 1.0, shadow, shadowIntensity );
	}
	#endif
	#endif
#endif`,Yg=`#if NUM_SPOT_LIGHT_COORDS > 0
	uniform mat4 spotLightMatrix[ NUM_SPOT_LIGHT_COORDS ];
	varying vec4 vSpotLightCoord[ NUM_SPOT_LIGHT_COORDS ];
#endif
#ifdef USE_SHADOWMAP
	#if NUM_SUN_LIGHT_SHADOWS > 0
		varying vec4 vSunShadowWorldPosition;
		varying vec3 vSunShadowWorldNormal;
	#endif
	#if NUM_DIR_LIGHT_SHADOWS > 0
		uniform mat4 directionalShadowMatrix[ NUM_DIR_LIGHT_SHADOWS ];
		varying vec4 vDirectionalShadowCoord[ NUM_DIR_LIGHT_SHADOWS ];
		struct DirectionalLightShadow {
			float shadowIntensity;
			float shadowBias;
			float shadowNormalBias;
			float shadowRadius;
			vec2 shadowMapSize;
		};
		uniform DirectionalLightShadow directionalLightShadows[ NUM_DIR_LIGHT_SHADOWS ];
	#endif
	#if NUM_SPOT_LIGHT_SHADOWS > 0
		struct SpotLightShadow {
			float shadowIntensity;
			float shadowBias;
			float shadowNormalBias;
			float shadowRadius;
			vec2 shadowMapSize;
		};
		uniform SpotLightShadow spotLightShadows[ NUM_SPOT_LIGHT_SHADOWS ];
	#endif
	#if NUM_POINT_LIGHT_SHADOWS > 0
		uniform mat4 pointShadowMatrix[ NUM_POINT_LIGHT_SHADOWS ];
		varying vec4 vPointShadowCoord[ NUM_POINT_LIGHT_SHADOWS ];
		struct PointLightShadow {
			float shadowIntensity;
			float shadowBias;
			float shadowNormalBias;
			float shadowRadius;
			vec2 shadowMapSize;
			float shadowCameraNear;
			float shadowCameraFar;
		};
		uniform PointLightShadow pointLightShadows[ NUM_POINT_LIGHT_SHADOWS ];
	#endif
#endif`,Zg=`#if ( defined( USE_SHADOWMAP ) && ( NUM_DIR_LIGHT_SHADOWS > 0 || NUM_SUN_LIGHT_SHADOWS > 0 || NUM_POINT_LIGHT_SHADOWS > 0 ) ) || ( NUM_SPOT_LIGHT_COORDS > 0 )
	#ifdef HAS_NORMAL
		vec3 shadowWorldNormal = transformNormalByInverseViewMatrix( transformedNormal, viewMatrix );
	#else
		vec3 shadowWorldNormal = vec3( 0.0 );
	#endif
	vec4 shadowWorldPosition;
#endif
#if defined( USE_SHADOWMAP )
	#if NUM_SUN_LIGHT_SHADOWS > 0
		vSunShadowWorldPosition = vec4( worldPosition.xyz, - mvPosition.z );
		vSunShadowWorldNormal = shadowWorldNormal;
	#endif
	#if NUM_DIR_LIGHT_SHADOWS > 0
		#pragma unroll_loop_start
		for ( int i = 0; i < NUM_DIR_LIGHT_SHADOWS; i ++ ) {
			shadowWorldPosition = worldPosition + vec4( shadowWorldNormal * directionalLightShadows[ i ].shadowNormalBias, 0 );
			vDirectionalShadowCoord[ i ] = directionalShadowMatrix[ i ] * shadowWorldPosition;
		}
		#pragma unroll_loop_end
	#endif
	#if NUM_POINT_LIGHT_SHADOWS > 0
		#pragma unroll_loop_start
		for ( int i = 0; i < NUM_POINT_LIGHT_SHADOWS; i ++ ) {
			shadowWorldPosition = worldPosition + vec4( shadowWorldNormal * pointLightShadows[ i ].shadowNormalBias, 0 );
			vPointShadowCoord[ i ] = pointShadowMatrix[ i ] * shadowWorldPosition;
		}
		#pragma unroll_loop_end
	#endif
#endif
#if NUM_SPOT_LIGHT_COORDS > 0
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_SPOT_LIGHT_COORDS; i ++ ) {
		shadowWorldPosition = worldPosition;
		#if ( defined( USE_SHADOWMAP ) && UNROLLED_LOOP_INDEX < NUM_SPOT_LIGHT_SHADOWS )
			shadowWorldPosition.xyz += shadowWorldNormal * spotLightShadows[ i ].shadowNormalBias;
		#endif
		vSpotLightCoord[ i ] = spotLightMatrix[ i ] * shadowWorldPosition;
	}
	#pragma unroll_loop_end
#endif`,Jg=`float getShadowMask() {
	float shadow = 1.0;
	#ifdef USE_SHADOWMAP
	#if NUM_SUN_LIGHT_SHADOWS > 0
	SunLightShadow sunLight;
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_SUN_LIGHT_SHADOWS; i ++ ) {
		sunLight = sunLightShadows[ i ];
		shadow *= receiveShadow ? getSunShadow( sunShadowMap[ i ], sunLight, UNROLLED_LOOP_INDEX ) : 1.0;
	}
	#pragma unroll_loop_end
	#endif
	#if NUM_DIR_LIGHT_SHADOWS > 0
	DirectionalLightShadow directionalLight;
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_DIR_LIGHT_SHADOWS; i ++ ) {
		directionalLight = directionalLightShadows[ i ];
		shadow *= receiveShadow ? getShadow( directionalShadowMap[ i ], directionalLight.shadowMapSize, directionalLight.shadowIntensity, directionalLight.shadowBias, directionalLight.shadowRadius, vDirectionalShadowCoord[ i ] ) : 1.0;
	}
	#pragma unroll_loop_end
	#endif
	#if NUM_SPOT_LIGHT_SHADOWS > 0
	SpotLightShadow spotLight;
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_SPOT_LIGHT_SHADOWS; i ++ ) {
		spotLight = spotLightShadows[ i ];
		shadow *= receiveShadow ? getShadow( spotShadowMap[ i ], spotLight.shadowMapSize, spotLight.shadowIntensity, spotLight.shadowBias, spotLight.shadowRadius, vSpotLightCoord[ i ] ) : 1.0;
	}
	#pragma unroll_loop_end
	#endif
	#if NUM_POINT_LIGHT_SHADOWS > 0 && ( defined( SHADOWMAP_TYPE_PCF ) || defined( SHADOWMAP_TYPE_BASIC ) )
	PointLightShadow pointLight;
	#pragma unroll_loop_start
	for ( int i = 0; i < NUM_POINT_LIGHT_SHADOWS; i ++ ) {
		pointLight = pointLightShadows[ i ];
		shadow *= receiveShadow ? getPointShadow( pointShadowMap[ i ], pointLight.shadowMapSize, pointLight.shadowIntensity, pointLight.shadowBias, pointLight.shadowRadius, vPointShadowCoord[ i ], pointLight.shadowCameraNear, pointLight.shadowCameraFar ) : 1.0;
	}
	#pragma unroll_loop_end
	#endif
	#endif
	return shadow;
}`,$g=`#ifdef USE_SKINNING
	mat4 boneMatX = getBoneMatrix( skinIndex.x );
	mat4 boneMatY = getBoneMatrix( skinIndex.y );
	mat4 boneMatZ = getBoneMatrix( skinIndex.z );
	mat4 boneMatW = getBoneMatrix( skinIndex.w );
#endif`,Kg=`#ifdef USE_SKINNING
	uniform mat4 bindMatrix;
	uniform mat4 bindMatrixInverse;
	uniform highp sampler2D boneTexture;
	mat4 getBoneMatrix( const in float i ) {
		int size = textureSize( boneTexture, 0 ).x;
		int j = int( i ) * 4;
		int x = j % size;
		int y = j / size;
		vec4 v1 = texelFetch( boneTexture, ivec2( x, y ), 0 );
		vec4 v2 = texelFetch( boneTexture, ivec2( x + 1, y ), 0 );
		vec4 v3 = texelFetch( boneTexture, ivec2( x + 2, y ), 0 );
		vec4 v4 = texelFetch( boneTexture, ivec2( x + 3, y ), 0 );
		return mat4( v1, v2, v3, v4 );
	}
#endif`,Qg=`#ifdef USE_SKINNING
	vec4 skinVertex = bindMatrix * vec4( transformed, 1.0 );
	vec4 skinned = vec4( 0.0 );
	skinned += boneMatX * skinVertex * skinWeight.x;
	skinned += boneMatY * skinVertex * skinWeight.y;
	skinned += boneMatZ * skinVertex * skinWeight.z;
	skinned += boneMatW * skinVertex * skinWeight.w;
	transformed = ( bindMatrixInverse * skinned ).xyz;
#endif`,jg=`#ifdef USE_SKINNING
	mat4 skinMatrix = mat4( 0.0 );
	skinMatrix += skinWeight.x * boneMatX;
	skinMatrix += skinWeight.y * boneMatY;
	skinMatrix += skinWeight.z * boneMatZ;
	skinMatrix += skinWeight.w * boneMatW;
	skinMatrix = bindMatrixInverse * skinMatrix * bindMatrix;
	objectNormal = vec4( skinMatrix * vec4( objectNormal, 0.0 ) ).xyz;
	#ifdef USE_TANGENT
		objectTangent = vec4( skinMatrix * vec4( objectTangent, 0.0 ) ).xyz;
	#endif
#endif`,t0=`float specularStrength;
#ifdef USE_SPECULARMAP
	vec4 texelSpecular = texture2D( specularMap, vSpecularMapUv );
	specularStrength = texelSpecular.r;
#else
	specularStrength = 1.0;
#endif`,e0=`#ifdef USE_SPECULARMAP
	uniform sampler2D specularMap;
#endif`,n0=`#if defined( TONE_MAPPING )
	gl_FragColor.rgb = toneMapping( gl_FragColor.rgb );
#endif`,i0=`#ifndef saturate
#define saturate( a ) clamp( a, 0.0, 1.0 )
#endif
uniform float toneMappingExposure;
vec3 LinearToneMapping( vec3 color ) {
	return saturate( toneMappingExposure * color );
}
vec3 ReinhardToneMapping( vec3 color ) {
	color *= toneMappingExposure;
	return saturate( color / ( vec3( 1.0 ) + color ) );
}
vec3 CineonToneMapping( vec3 color ) {
	color *= toneMappingExposure;
	color = max( vec3( 0.0 ), color - 0.004 );
	return pow( ( color * ( 6.2 * color + 0.5 ) ) / ( color * ( 6.2 * color + 1.7 ) + 0.06 ), vec3( 2.2 ) );
}
vec3 RRTAndODTFit( vec3 v ) {
	vec3 a = v * ( v + 0.0245786 ) - 0.000090537;
	vec3 b = v * ( 0.983729 * v + 0.4329510 ) + 0.238081;
	return a / b;
}
vec3 ACESFilmicToneMapping( vec3 color ) {
	const mat3 ACESInputMat = mat3(
		vec3( 0.59719, 0.07600, 0.02840 ),		vec3( 0.35458, 0.90834, 0.13383 ),
		vec3( 0.04823, 0.01566, 0.83777 )
	);
	const mat3 ACESOutputMat = mat3(
		vec3(  1.60475, -0.10208, -0.00327 ),		vec3( -0.53108,  1.10813, -0.07276 ),
		vec3( -0.07367, -0.00605,  1.07602 )
	);
	color *= toneMappingExposure / 0.6;
	color = ACESInputMat * color;
	color = RRTAndODTFit( color );
	color = ACESOutputMat * color;
	return saturate( color );
}
const mat3 LINEAR_REC2020_TO_LINEAR_SRGB = mat3(
	vec3( 1.6605, - 0.1246, - 0.0182 ),
	vec3( - 0.5876, 1.1329, - 0.1006 ),
	vec3( - 0.0728, - 0.0083, 1.1187 )
);
const mat3 LINEAR_SRGB_TO_LINEAR_REC2020 = mat3(
	vec3( 0.6274, 0.0691, 0.0164 ),
	vec3( 0.3293, 0.9195, 0.0880 ),
	vec3( 0.0433, 0.0113, 0.8956 )
);
vec3 agxDefaultContrastApprox( vec3 x ) {
	vec3 x2 = x * x;
	vec3 x4 = x2 * x2;
	return + 15.5 * x4 * x2
		- 40.14 * x4 * x
		+ 31.96 * x4
		- 6.868 * x2 * x
		+ 0.4298 * x2
		+ 0.1191 * x
		- 0.00232;
}
vec3 AgXToneMapping( vec3 color ) {
	const mat3 AgXInsetMatrix = mat3(
		vec3( 0.856627153315983, 0.137318972929847, 0.11189821299995 ),
		vec3( 0.0951212405381588, 0.761241990602591, 0.0767994186031903 ),
		vec3( 0.0482516061458583, 0.101439036467562, 0.811302368396859 )
	);
	const mat3 AgXOutsetMatrix = mat3(
		vec3( 1.1271005818144368, - 0.1413297634984383, - 0.14132976349843826 ),
		vec3( - 0.11060664309660323, 1.157823702216272, - 0.11060664309660294 ),
		vec3( - 0.016493938717834573, - 0.016493938717834257, 1.2519364065950405 )
	);
	const float AgxMinEv = - 12.47393;	const float AgxMaxEv = 4.026069;
	color *= toneMappingExposure;
	color = LINEAR_SRGB_TO_LINEAR_REC2020 * color;
	color = AgXInsetMatrix * color;
	color = max( color, 1e-10 );	color = log2( color );
	color = ( color - AgxMinEv ) / ( AgxMaxEv - AgxMinEv );
	color = clamp( color, 0.0, 1.0 );
	color = agxDefaultContrastApprox( color );
	color = AgXOutsetMatrix * color;
	color = pow( max( vec3( 0.0 ), color ), vec3( 2.2 ) );
	color = LINEAR_REC2020_TO_LINEAR_SRGB * color;
	color = clamp( color, 0.0, 1.0 );
	return color;
}
vec3 NeutralToneMapping( vec3 color ) {
	const float StartCompression = 0.8 - 0.04;
	const float Desaturation = 0.15;
	color *= toneMappingExposure;
	float x = min( color.r, min( color.g, color.b ) );
	float offset = x < 0.08 ? x - 6.25 * x * x : 0.04;
	color -= offset;
	float peak = max( color.r, max( color.g, color.b ) );
	if ( peak < StartCompression ) return color;
	float d = 1. - StartCompression;
	float newPeak = 1. - d * d / ( peak + d - StartCompression );
	color *= newPeak / peak;
	float g = 1. - 1. / ( Desaturation * ( peak - newPeak ) + 1. );
	return mix( color, vec3( newPeak ), g );
}
vec3 CustomToneMapping( vec3 color ) { return color; }`,s0=`#ifdef USE_TRANSMISSION
	material.transmission = transmission;
	material.transmissionAlpha = 1.0;
	material.thickness = thickness;
	material.attenuationDistance = attenuationDistance;
	material.attenuationColor = attenuationColor;
	#ifdef USE_TRANSMISSIONMAP
		material.transmission *= texture2D( transmissionMap, vTransmissionMapUv ).r;
	#endif
	#ifdef USE_THICKNESSMAP
		material.thickness *= texture2D( thicknessMap, vThicknessMapUv ).g;
	#endif
	vec3 pos = vWorldPosition;
	vec3 v = normalize( cameraPosition - pos );
	vec3 n = transformNormalByInverseViewMatrix( normal, viewMatrix );
	vec4 transmitted = getIBLVolumeRefraction(
		n, v, material.roughness, material.diffuseContribution, material.specularColorBlended, material.specularF90,
		pos, modelMatrix, viewMatrix, projectionMatrix, material.dispersion, material.ior, material.thickness,
		material.attenuationColor, material.attenuationDistance );
	material.transmissionAlpha = mix( material.transmissionAlpha, transmitted.a, material.transmission );
	totalDiffuse = mix( totalDiffuse, transmitted.rgb, material.transmission );
#endif`,r0=`#ifdef USE_TRANSMISSION
	uniform float transmission;
	uniform float thickness;
	uniform float attenuationDistance;
	uniform vec3 attenuationColor;
	#ifdef USE_TRANSMISSIONMAP
		uniform sampler2D transmissionMap;
	#endif
	#ifdef USE_THICKNESSMAP
		uniform sampler2D thicknessMap;
	#endif
	uniform vec2 transmissionSamplerSize;
	uniform sampler2D transmissionSamplerMap;
	uniform mat4 modelMatrix;
	uniform mat4 projectionMatrix;
	varying vec3 vWorldPosition;
	float w0( float a ) {
		return ( 1.0 / 6.0 ) * ( a * ( a * ( - a + 3.0 ) - 3.0 ) + 1.0 );
	}
	float w1( float a ) {
		return ( 1.0 / 6.0 ) * ( a *  a * ( 3.0 * a - 6.0 ) + 4.0 );
	}
	float w2( float a ){
		return ( 1.0 / 6.0 ) * ( a * ( a * ( - 3.0 * a + 3.0 ) + 3.0 ) + 1.0 );
	}
	float w3( float a ) {
		return ( 1.0 / 6.0 ) * ( a * a * a );
	}
	float g0( float a ) {
		return w0( a ) + w1( a );
	}
	float g1( float a ) {
		return w2( a ) + w3( a );
	}
	float h0( float a ) {
		return - 1.0 + w1( a ) / ( w0( a ) + w1( a ) );
	}
	float h1( float a ) {
		return 1.0 + w3( a ) / ( w2( a ) + w3( a ) );
	}
	vec4 bicubic( sampler2D tex, vec2 uv, vec4 texelSize, float lod ) {
		uv = uv * texelSize.zw + 0.5;
		vec2 iuv = floor( uv );
		vec2 fuv = fract( uv );
		float g0x = g0( fuv.x );
		float g1x = g1( fuv.x );
		float h0x = h0( fuv.x );
		float h1x = h1( fuv.x );
		float h0y = h0( fuv.y );
		float h1y = h1( fuv.y );
		vec2 p0 = ( vec2( iuv.x + h0x, iuv.y + h0y ) - 0.5 ) * texelSize.xy;
		vec2 p1 = ( vec2( iuv.x + h1x, iuv.y + h0y ) - 0.5 ) * texelSize.xy;
		vec2 p2 = ( vec2( iuv.x + h0x, iuv.y + h1y ) - 0.5 ) * texelSize.xy;
		vec2 p3 = ( vec2( iuv.x + h1x, iuv.y + h1y ) - 0.5 ) * texelSize.xy;
		return g0( fuv.y ) * ( g0x * textureLod( tex, p0, lod ) + g1x * textureLod( tex, p1, lod ) ) +
			g1( fuv.y ) * ( g0x * textureLod( tex, p2, lod ) + g1x * textureLod( tex, p3, lod ) );
	}
	vec4 textureBicubic( sampler2D sampler, vec2 uv, float lod ) {
		vec2 fLodSize = vec2( textureSize( sampler, int( lod ) ) );
		vec2 cLodSize = vec2( textureSize( sampler, int( lod + 1.0 ) ) );
		vec2 fLodSizeInv = 1.0 / fLodSize;
		vec2 cLodSizeInv = 1.0 / cLodSize;
		vec4 fSample = bicubic( sampler, uv, vec4( fLodSizeInv, fLodSize ), floor( lod ) );
		vec4 cSample = bicubic( sampler, uv, vec4( cLodSizeInv, cLodSize ), ceil( lod ) );
		return mix( fSample, cSample, fract( lod ) );
	}
	vec3 getVolumeTransmissionRay( const in vec3 n, const in vec3 v, const in float thickness, const in float ior, const in mat4 modelMatrix ) {
		vec3 refractionVector = refract( - v, normalize( n ), 1.0 / ior );
		vec3 modelScale;
		modelScale.x = length( vec3( modelMatrix[ 0 ].xyz ) );
		modelScale.y = length( vec3( modelMatrix[ 1 ].xyz ) );
		modelScale.z = length( vec3( modelMatrix[ 2 ].xyz ) );
		return normalize( refractionVector ) * thickness * modelScale;
	}
	float applyIorToRoughness( const in float roughness, const in float ior ) {
		return roughness * clamp( ior * 2.0 - 2.0, 0.0, 1.0 );
	}
	vec4 getTransmissionSample( const in vec2 fragCoord, const in float roughness, const in float ior ) {
		float lod = log2( transmissionSamplerSize.x ) * applyIorToRoughness( roughness, ior );
		return textureBicubic( transmissionSamplerMap, fragCoord.xy, lod );
	}
	vec3 volumeAttenuation( const in float transmissionDistance, const in vec3 attenuationColor, const in float attenuationDistance ) {
		if ( isinf( attenuationDistance ) ) {
			return vec3( 1.0 );
		} else {
			vec3 attenuationCoefficient = -log( attenuationColor ) / attenuationDistance;
			vec3 transmittance = exp( - attenuationCoefficient * transmissionDistance );			return transmittance;
		}
	}
	vec4 getIBLVolumeRefraction( const in vec3 n, const in vec3 v, const in float roughness, const in vec3 diffuseColor,
		const in vec3 specularColor, const in float specularF90, const in vec3 position, const in mat4 modelMatrix,
		const in mat4 viewMatrix, const in mat4 projMatrix, const in float dispersion, const in float ior, const in float thickness,
		const in vec3 attenuationColor, const in float attenuationDistance ) {
		vec4 transmittedLight;
		vec3 transmittance;
		#ifdef USE_DISPERSION
			float halfSpread = ( ior - 1.0 ) * 0.025 * dispersion;
			vec3 iors = vec3( ior - halfSpread, ior, ior + halfSpread );
			for ( int i = 0; i < 3; i ++ ) {
				vec3 transmissionRay = getVolumeTransmissionRay( n, v, thickness, iors[ i ], modelMatrix );
				vec3 refractedRayExit = position + transmissionRay;
				vec4 ndcPos = projMatrix * viewMatrix * vec4( refractedRayExit, 1.0 );
				vec2 refractionCoords = ndcPos.xy / ndcPos.w;
				refractionCoords += 1.0;
				refractionCoords /= 2.0;
				vec4 transmissionSample = getTransmissionSample( refractionCoords, roughness, iors[ i ] );
				transmittedLight[ i ] = transmissionSample[ i ];
				transmittedLight.a += transmissionSample.a;
				transmittance[ i ] = diffuseColor[ i ] * volumeAttenuation( length( transmissionRay ), attenuationColor, attenuationDistance )[ i ];
			}
			transmittedLight.a /= 3.0;
		#else
			vec3 transmissionRay = getVolumeTransmissionRay( n, v, thickness, ior, modelMatrix );
			vec3 refractedRayExit = position + transmissionRay;
			vec4 ndcPos = projMatrix * viewMatrix * vec4( refractedRayExit, 1.0 );
			vec2 refractionCoords = ndcPos.xy / ndcPos.w;
			refractionCoords += 1.0;
			refractionCoords /= 2.0;
			transmittedLight = getTransmissionSample( refractionCoords, roughness, ior );
			transmittance = diffuseColor * volumeAttenuation( length( transmissionRay ), attenuationColor, attenuationDistance );
		#endif
		vec3 attenuatedColor = transmittance * transmittedLight.rgb;
		vec3 F = EnvironmentBRDF( n, v, specularColor, specularF90, roughness );
		float transmittanceFactor = ( transmittance.r + transmittance.g + transmittance.b ) / 3.0;
		return vec4( ( 1.0 - F ) * attenuatedColor, 1.0 - ( 1.0 - transmittedLight.a ) * transmittanceFactor );
	}
#endif`,a0=`#if defined( USE_UV ) || defined( USE_ANISOTROPY )
	varying vec2 vUv;
#endif
#ifdef USE_MAP
	varying vec2 vMapUv;
#endif
#ifdef USE_ALPHAMAP
	varying vec2 vAlphaMapUv;
#endif
#ifdef USE_LIGHTMAP
	varying vec2 vLightMapUv;
#endif
#ifdef USE_AOMAP
	varying vec2 vAoMapUv;
#endif
#ifdef USE_BUMPMAP
	varying vec2 vBumpMapUv;
#endif
#ifdef USE_NORMALMAP
	varying vec2 vNormalMapUv;
#endif
#ifdef USE_EMISSIVEMAP
	varying vec2 vEmissiveMapUv;
#endif
#ifdef USE_METALNESSMAP
	varying vec2 vMetalnessMapUv;
#endif
#ifdef USE_ROUGHNESSMAP
	varying vec2 vRoughnessMapUv;
#endif
#ifdef USE_DIFFUSE_ROUGHNESSMAP
	varying vec2 vDiffuseRoughnessMapUv;
#endif
#ifdef USE_ANISOTROPYMAP
	varying vec2 vAnisotropyMapUv;
#endif
#ifdef USE_CLEARCOATMAP
	varying vec2 vClearcoatMapUv;
#endif
#ifdef USE_CLEARCOAT_NORMALMAP
	varying vec2 vClearcoatNormalMapUv;
#endif
#ifdef USE_CLEARCOAT_ROUGHNESSMAP
	varying vec2 vClearcoatRoughnessMapUv;
#endif
#ifdef USE_IRIDESCENCEMAP
	varying vec2 vIridescenceMapUv;
#endif
#ifdef USE_IRIDESCENCE_THICKNESSMAP
	varying vec2 vIridescenceThicknessMapUv;
#endif
#ifdef USE_SHEEN_COLORMAP
	varying vec2 vSheenColorMapUv;
#endif
#ifdef USE_SHEEN_ROUGHNESSMAP
	varying vec2 vSheenRoughnessMapUv;
#endif
#ifdef USE_SPECULARMAP
	varying vec2 vSpecularMapUv;
#endif
#ifdef USE_SPECULAR_COLORMAP
	varying vec2 vSpecularColorMapUv;
#endif
#ifdef USE_SPECULAR_INTENSITYMAP
	varying vec2 vSpecularIntensityMapUv;
#endif
#ifdef USE_TRANSMISSIONMAP
	uniform mat3 transmissionMapTransform;
	varying vec2 vTransmissionMapUv;
#endif
#ifdef USE_THICKNESSMAP
	uniform mat3 thicknessMapTransform;
	varying vec2 vThicknessMapUv;
#endif`,o0=`#if defined( USE_UV ) || defined( USE_ANISOTROPY )
	varying vec2 vUv;
#endif
#ifdef USE_MAP
	uniform mat3 mapTransform;
	varying vec2 vMapUv;
#endif
#ifdef USE_ALPHAMAP
	uniform mat3 alphaMapTransform;
	varying vec2 vAlphaMapUv;
#endif
#ifdef USE_LIGHTMAP
	uniform mat3 lightMapTransform;
	varying vec2 vLightMapUv;
#endif
#ifdef USE_AOMAP
	uniform mat3 aoMapTransform;
	varying vec2 vAoMapUv;
#endif
#ifdef USE_BUMPMAP
	uniform mat3 bumpMapTransform;
	varying vec2 vBumpMapUv;
#endif
#ifdef USE_NORMALMAP
	uniform mat3 normalMapTransform;
	varying vec2 vNormalMapUv;
#endif
#ifdef USE_DISPLACEMENTMAP
	uniform mat3 displacementMapTransform;
	varying vec2 vDisplacementMapUv;
#endif
#ifdef USE_EMISSIVEMAP
	uniform mat3 emissiveMapTransform;
	varying vec2 vEmissiveMapUv;
#endif
#ifdef USE_METALNESSMAP
	uniform mat3 metalnessMapTransform;
	varying vec2 vMetalnessMapUv;
#endif
#ifdef USE_ROUGHNESSMAP
	uniform mat3 roughnessMapTransform;
	varying vec2 vRoughnessMapUv;
#endif
#ifdef USE_DIFFUSE_ROUGHNESSMAP
	uniform mat3 diffuseRoughnessMapTransform;
	varying vec2 vDiffuseRoughnessMapUv;
#endif
#ifdef USE_ANISOTROPYMAP
	uniform mat3 anisotropyMapTransform;
	varying vec2 vAnisotropyMapUv;
#endif
#ifdef USE_CLEARCOATMAP
	uniform mat3 clearcoatMapTransform;
	varying vec2 vClearcoatMapUv;
#endif
#ifdef USE_CLEARCOAT_NORMALMAP
	uniform mat3 clearcoatNormalMapTransform;
	varying vec2 vClearcoatNormalMapUv;
#endif
#ifdef USE_CLEARCOAT_ROUGHNESSMAP
	uniform mat3 clearcoatRoughnessMapTransform;
	varying vec2 vClearcoatRoughnessMapUv;
#endif
#ifdef USE_SHEEN_COLORMAP
	uniform mat3 sheenColorMapTransform;
	varying vec2 vSheenColorMapUv;
#endif
#ifdef USE_SHEEN_ROUGHNESSMAP
	uniform mat3 sheenRoughnessMapTransform;
	varying vec2 vSheenRoughnessMapUv;
#endif
#ifdef USE_IRIDESCENCEMAP
	uniform mat3 iridescenceMapTransform;
	varying vec2 vIridescenceMapUv;
#endif
#ifdef USE_IRIDESCENCE_THICKNESSMAP
	uniform mat3 iridescenceThicknessMapTransform;
	varying vec2 vIridescenceThicknessMapUv;
#endif
#ifdef USE_SPECULARMAP
	uniform mat3 specularMapTransform;
	varying vec2 vSpecularMapUv;
#endif
#ifdef USE_SPECULAR_COLORMAP
	uniform mat3 specularColorMapTransform;
	varying vec2 vSpecularColorMapUv;
#endif
#ifdef USE_SPECULAR_INTENSITYMAP
	uniform mat3 specularIntensityMapTransform;
	varying vec2 vSpecularIntensityMapUv;
#endif
#ifdef USE_TRANSMISSIONMAP
	uniform mat3 transmissionMapTransform;
	varying vec2 vTransmissionMapUv;
#endif
#ifdef USE_THICKNESSMAP
	uniform mat3 thicknessMapTransform;
	varying vec2 vThicknessMapUv;
#endif`,l0=`#if defined( USE_UV ) || defined( USE_ANISOTROPY )
	vUv = vec3( uv, 1 ).xy;
#endif
#ifdef USE_MAP
	vMapUv = ( mapTransform * vec3( MAP_UV, 1 ) ).xy;
#endif
#ifdef USE_ALPHAMAP
	vAlphaMapUv = ( alphaMapTransform * vec3( ALPHAMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_LIGHTMAP
	vLightMapUv = ( lightMapTransform * vec3( LIGHTMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_AOMAP
	vAoMapUv = ( aoMapTransform * vec3( AOMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_BUMPMAP
	vBumpMapUv = ( bumpMapTransform * vec3( BUMPMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_NORMALMAP
	vNormalMapUv = ( normalMapTransform * vec3( NORMALMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_DISPLACEMENTMAP
	vDisplacementMapUv = ( displacementMapTransform * vec3( DISPLACEMENTMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_EMISSIVEMAP
	vEmissiveMapUv = ( emissiveMapTransform * vec3( EMISSIVEMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_METALNESSMAP
	vMetalnessMapUv = ( metalnessMapTransform * vec3( METALNESSMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_ROUGHNESSMAP
	vRoughnessMapUv = ( roughnessMapTransform * vec3( ROUGHNESSMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_DIFFUSE_ROUGHNESSMAP
	vDiffuseRoughnessMapUv = ( diffuseRoughnessMapTransform * vec3( DIFFUSE_ROUGHNESSMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_ANISOTROPYMAP
	vAnisotropyMapUv = ( anisotropyMapTransform * vec3( ANISOTROPYMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_CLEARCOATMAP
	vClearcoatMapUv = ( clearcoatMapTransform * vec3( CLEARCOATMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_CLEARCOAT_NORMALMAP
	vClearcoatNormalMapUv = ( clearcoatNormalMapTransform * vec3( CLEARCOAT_NORMALMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_CLEARCOAT_ROUGHNESSMAP
	vClearcoatRoughnessMapUv = ( clearcoatRoughnessMapTransform * vec3( CLEARCOAT_ROUGHNESSMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_IRIDESCENCEMAP
	vIridescenceMapUv = ( iridescenceMapTransform * vec3( IRIDESCENCEMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_IRIDESCENCE_THICKNESSMAP
	vIridescenceThicknessMapUv = ( iridescenceThicknessMapTransform * vec3( IRIDESCENCE_THICKNESSMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_SHEEN_COLORMAP
	vSheenColorMapUv = ( sheenColorMapTransform * vec3( SHEEN_COLORMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_SHEEN_ROUGHNESSMAP
	vSheenRoughnessMapUv = ( sheenRoughnessMapTransform * vec3( SHEEN_ROUGHNESSMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_SPECULARMAP
	vSpecularMapUv = ( specularMapTransform * vec3( SPECULARMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_SPECULAR_COLORMAP
	vSpecularColorMapUv = ( specularColorMapTransform * vec3( SPECULAR_COLORMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_SPECULAR_INTENSITYMAP
	vSpecularIntensityMapUv = ( specularIntensityMapTransform * vec3( SPECULAR_INTENSITYMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_TRANSMISSIONMAP
	vTransmissionMapUv = ( transmissionMapTransform * vec3( TRANSMISSIONMAP_UV, 1 ) ).xy;
#endif
#ifdef USE_THICKNESSMAP
	vThicknessMapUv = ( thicknessMapTransform * vec3( THICKNESSMAP_UV, 1 ) ).xy;
#endif`;var c0=`#if defined( USE_ENVMAP ) || defined( DISTANCE ) || defined ( USE_SHADOWMAP ) || defined ( USE_TRANSMISSION ) || NUM_SPOT_LIGHT_COORDS > 0
	vec4 worldPosition = vec4( transformed, 1.0 );
	#ifdef USE_BATCHING
		worldPosition = batchingMatrix * worldPosition;
	#endif
	#ifdef USE_INSTANCING
		worldPosition = instanceMatrix * worldPosition;
	#endif
	worldPosition = modelMatrix * worldPosition;
#endif`,h0=`varying vec2 vUv;
uniform mat3 uvTransform;
void main() {
	vUv = ( uvTransform * vec3( uv, 1 ) ).xy;
	gl_Position = vec4( position.xy, 1.0, 1.0 );
}`,u0=`uniform sampler2D t2D;
uniform float backgroundIntensity;
varying vec2 vUv;
void main() {
	vec4 texColor = texture2D( t2D, vUv );
	#ifdef DECODE_VIDEO_TEXTURE
		texColor = vec4( mix( pow( texColor.rgb * 0.9478672986 + vec3( 0.0521327014 ), vec3( 2.4 ) ), texColor.rgb * 0.0773993808, vec3( lessThanEqual( texColor.rgb, vec3( 0.04045 ) ) ) ), texColor.w );
	#endif
	texColor.rgb *= backgroundIntensity;
	gl_FragColor = texColor;
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
}`,d0=`varying vec3 vWorldDirection;
#include <common>
void main() {
	vWorldDirection = transformDirection( position, modelMatrix );
	#include <begin_vertex>
	#include <project_vertex>
	gl_Position.z = gl_Position.w;
}`,f0=`uniform float backgroundBlurriness;
uniform float backgroundIntensity;
uniform mat3 backgroundRotation;
varying vec3 vWorldDirection;
#include <envmap_common_pars_fragment>
void main() {
	#ifdef ENVMAP_TYPE_PMREM
		vec4 texColor = textureLod( envMap, backgroundRotation * vWorldDirection, roughnessToMip( backgroundBlurriness ) );
	#else
		vec4 texColor = textureCube( envMap, backgroundRotation * vWorldDirection );
	#endif
	texColor.rgb *= backgroundIntensity;
	gl_FragColor = texColor;
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
}`,p0=`varying vec3 vWorldDirection;
#include <common>
void main() {
	vWorldDirection = transformDirection( position, modelMatrix );
	#include <begin_vertex>
	#include <project_vertex>
	gl_Position.z = gl_Position.w;
}`,m0=`uniform samplerCube tCube;
uniform float tFlip;
uniform float opacity;
varying vec3 vWorldDirection;
void main() {
	vec4 texColor = textureCube( tCube, vec3( tFlip * vWorldDirection.x, vWorldDirection.yz ) );
	gl_FragColor = texColor;
	gl_FragColor.a *= opacity;
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
}`,g0=`#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <displacementmap_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
varying vec2 vHighPrecisionZW;
void main() {
	#include <uv_vertex>
	#include <batching_vertex>
	#include <skinbase_vertex>
	#include <morphinstance_vertex>
	#ifdef USE_DISPLACEMENTMAP
		#include <beginnormal_vertex>
		#include <morphnormal_vertex>
		#include <skinnormal_vertex>
	#endif
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <displacementmap_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	vHighPrecisionZW = gl_Position.zw;
}`,_0=`#if DEPTH_PACKING == 3200
	uniform float opacity;
#endif
#include <common>
#include <packing>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
varying vec2 vHighPrecisionZW;
void main() {
	vec4 diffuseColor = vec4( 1.0 );
	#include <clipping_planes_fragment>
	#if DEPTH_PACKING == 3200
		diffuseColor.a = opacity;
	#endif
	#include <map_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	#include <logdepthbuf_fragment>
	#ifdef USE_REVERSED_DEPTH_BUFFER
		float fragCoordZ = vHighPrecisionZW[ 0 ] / vHighPrecisionZW[ 1 ];
	#else
		float fragCoordZ = 0.5 * vHighPrecisionZW[ 0 ] / vHighPrecisionZW[ 1 ] + 0.5;
	#endif
	#if DEPTH_PACKING == 3200
		gl_FragColor = vec4( vec3( 1.0 - fragCoordZ ), opacity );
	#elif DEPTH_PACKING == 3201
		gl_FragColor = packDepthToRGBA( fragCoordZ );
	#elif DEPTH_PACKING == 3202
		gl_FragColor = vec4( packDepthToRGB( fragCoordZ ), 1.0 );
	#elif DEPTH_PACKING == 3203
		gl_FragColor = vec4( packDepthToRG( fragCoordZ ), 0.0, 1.0 );
	#endif
}`,x0=`#define DISTANCE
varying vec3 vWorldPosition;
#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <displacementmap_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	#include <batching_vertex>
	#include <skinbase_vertex>
	#include <morphinstance_vertex>
	#ifdef USE_DISPLACEMENTMAP
		#include <beginnormal_vertex>
		#include <morphnormal_vertex>
		#include <skinnormal_vertex>
	#endif
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <displacementmap_vertex>
	#include <project_vertex>
	#include <worldpos_vertex>
	#include <clipping_planes_vertex>
	vWorldPosition = worldPosition.xyz;
}`,v0=`#define DISTANCE
uniform vec3 referencePosition;
uniform float nearDistance;
uniform float farDistance;
varying vec3 vWorldPosition;
#include <common>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( 1.0 );
	#include <clipping_planes_fragment>
	#include <map_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	float dist = length( vWorldPosition - referencePosition );
	dist = ( dist - nearDistance ) / ( farDistance - nearDistance );
	dist = saturate( dist );
	gl_FragColor = vec4( dist, 0.0, 0.0, 1.0 );
}`,y0=`varying vec3 vWorldDirection;
#include <common>
void main() {
	vWorldDirection = transformDirection( position, modelMatrix );
	#include <begin_vertex>
	#include <project_vertex>
}`,M0=`uniform sampler2D tEquirect;
varying vec3 vWorldDirection;
#include <common>
void main() {
	vec3 direction = normalize( vWorldDirection );
	vec2 sampleUV = equirectUv( direction );
	gl_FragColor = texture2D( tEquirect, sampleUV );
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
}`,S0=`uniform float scale;
attribute float lineDistance;
varying float vLineDistance;
#include <common>
#include <uv_pars_vertex>
#include <color_pars_vertex>
#include <fog_pars_vertex>
#include <morphtarget_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	vLineDistance = scale * lineDistance;
	#include <uv_vertex>
	#include <color_vertex>
	#include <morphinstance_vertex>
	#include <morphcolor_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	#include <fog_vertex>
}`,b0=`uniform vec3 diffuse;
uniform float opacity;
uniform float dashSize;
uniform float totalSize;
varying float vLineDistance;
#include <common>
#include <color_pars_fragment>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <fog_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	if ( mod( vLineDistance, totalSize ) > dashSize ) {
		discard;
	}
	vec3 outgoingLight = vec3( 0.0 );
	#include <logdepthbuf_fragment>
	#include <map_fragment>
	#include <color_fragment>
	outgoingLight = diffuseColor.rgb;
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
}`,E0=`#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <envmap_pars_vertex>
#include <color_pars_vertex>
#include <fog_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	#include <color_vertex>
	#include <morphinstance_vertex>
	#include <morphcolor_vertex>
	#include <batching_vertex>
	#if defined ( USE_ENVMAP ) || defined ( USE_SKINNING )
		#include <beginnormal_vertex>
		#include <morphnormal_vertex>
		#include <skinbase_vertex>
		#include <skinnormal_vertex>
		#include <defaultnormal_vertex>
	#endif
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	#include <worldpos_vertex>
	#include <envmap_vertex>
	#include <fog_vertex>
}`,T0=`uniform vec3 diffuse;
uniform float opacity;
#ifndef FLAT_SHADED
	varying vec3 vNormal;
#endif
#include <common>
#include <dithering_pars_fragment>
#include <color_pars_fragment>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <aomap_pars_fragment>
#include <lightmap_pars_fragment>
#include <envmap_common_pars_fragment>
#include <envmap_pars_fragment>
#include <fog_pars_fragment>
#include <specularmap_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	#include <logdepthbuf_fragment>
	#include <map_fragment>
	#include <color_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	#include <specularmap_fragment>
	ReflectedLight reflectedLight = ReflectedLight( vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ) );
	#ifdef USE_LIGHTMAP
		vec4 lightMapTexel = texture2D( lightMap, vLightMapUv );
		reflectedLight.indirectDiffuse += lightMapTexel.rgb * lightMapIntensity * RECIPROCAL_PI;
	#else
		reflectedLight.indirectDiffuse += vec3( 1.0 );
	#endif
	#include <aomap_fragment>
	reflectedLight.indirectDiffuse *= diffuseColor.rgb;
	vec3 outgoingLight = reflectedLight.indirectDiffuse;
	#include <envmap_fragment>
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
	#include <dithering_fragment>
}`,w0=`#define LAMBERT
varying vec3 vViewPosition;
#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <displacementmap_pars_vertex>
#include <envmap_pars_vertex>
#include <color_pars_vertex>
#include <fog_pars_vertex>
#include <normal_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <shadowmap_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	#include <color_vertex>
	#include <morphinstance_vertex>
	#include <morphcolor_vertex>
	#include <batching_vertex>
	#include <beginnormal_vertex>
	#include <morphnormal_vertex>
	#include <skinbase_vertex>
	#include <skinnormal_vertex>
	#include <defaultnormal_vertex>
	#include <normal_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <displacementmap_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	vViewPosition = - mvPosition.xyz;
	#include <worldpos_vertex>
	#include <envmap_vertex>
	#include <shadowmap_vertex>
	#include <fog_vertex>
}`,A0=`#define LAMBERT
uniform vec3 diffuse;
uniform vec3 emissive;
uniform float opacity;
#include <common>
#include <dithering_pars_fragment>
#include <color_pars_fragment>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <aomap_pars_fragment>
#include <lightmap_pars_fragment>
#include <emissivemap_pars_fragment>
#include <envmap_common_pars_fragment>
#include <envmap_pars_fragment>
#include <envmap_physical_pars_fragment>
#include <fog_pars_fragment>
#include <bsdfs>
#include <lights_pars_begin>
#include <normal_pars_fragment>
#include <lights_lambert_pars_fragment>
#include <shadowmap_pars_fragment>
#include <bumpmap_pars_fragment>
#include <normalmap_pars_fragment>
#include <specularmap_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	ReflectedLight reflectedLight = ReflectedLight( vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ) );
	vec3 totalEmissiveRadiance = emissive;
	#include <logdepthbuf_fragment>
	#include <map_fragment>
	#include <color_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	#include <specularmap_fragment>
	#include <normal_fragment_begin>
	#include <normal_fragment_maps>
	#include <emissivemap_fragment>
	#include <lights_lambert_fragment>
	#include <lights_fragment_begin>
	#include <lights_fragment_maps>
	#include <lights_fragment_end>
	#include <aomap_fragment>
	vec3 outgoingLight = reflectedLight.directDiffuse + reflectedLight.indirectDiffuse + totalEmissiveRadiance;
	#include <envmap_fragment>
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
	#include <dithering_fragment>
}`,R0=`#define MATCAP
varying vec3 vViewPosition;
#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <color_pars_vertex>
#include <displacementmap_pars_vertex>
#include <fog_pars_vertex>
#include <normal_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	#include <color_vertex>
	#include <morphinstance_vertex>
	#include <morphcolor_vertex>
	#include <batching_vertex>
	#include <beginnormal_vertex>
	#include <morphnormal_vertex>
	#include <skinbase_vertex>
	#include <skinnormal_vertex>
	#include <defaultnormal_vertex>
	#include <normal_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <displacementmap_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	#include <fog_vertex>
	vViewPosition = - mvPosition.xyz;
}`,C0=`#define MATCAP
uniform vec3 diffuse;
uniform float opacity;
uniform sampler2D matcap;
varying vec3 vViewPosition;
#include <common>
#include <dithering_pars_fragment>
#include <color_pars_fragment>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <fog_pars_fragment>
#include <normal_pars_fragment>
#include <bumpmap_pars_fragment>
#include <normalmap_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	#include <logdepthbuf_fragment>
	#include <map_fragment>
	#include <color_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	#include <normal_fragment_begin>
	#include <normal_fragment_maps>
	vec3 viewDir = normalize( vViewPosition );
	vec3 x = normalize( vec3( viewDir.z, 0.0, - viewDir.x ) );
	vec3 y = cross( viewDir, x );
	vec2 uv = vec2( dot( x, normal ), dot( y, normal ) ) * 0.495 + 0.5;
	#ifdef USE_MATCAP
		vec4 matcapColor = texture2D( matcap, uv );
	#else
		vec4 matcapColor = vec4( vec3( mix( 0.2, 0.8, uv.y ) ), 1.0 );
	#endif
	vec3 outgoingLight = diffuseColor.rgb * matcapColor.rgb;
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
	#include <dithering_fragment>
}`,I0=`#define NORMAL
#if defined( FLAT_SHADED ) || defined( USE_BUMPMAP ) || defined( USE_NORMALMAP_TANGENTSPACE )
	varying vec3 vViewPosition;
#endif
#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <displacementmap_pars_vertex>
#include <normal_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	#include <batching_vertex>
	#include <beginnormal_vertex>
	#include <morphinstance_vertex>
	#include <morphnormal_vertex>
	#include <skinbase_vertex>
	#include <skinnormal_vertex>
	#include <defaultnormal_vertex>
	#include <normal_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <displacementmap_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
#if defined( FLAT_SHADED ) || defined( USE_BUMPMAP ) || defined( USE_NORMALMAP_TANGENTSPACE )
	vViewPosition = - mvPosition.xyz;
#endif
}`,P0=`#define NORMAL
uniform float opacity;
#if defined( FLAT_SHADED ) || defined( USE_BUMPMAP ) || defined( USE_NORMALMAP_TANGENTSPACE )
	varying vec3 vViewPosition;
#endif
#include <uv_pars_fragment>
#include <normal_pars_fragment>
#include <bumpmap_pars_fragment>
#include <normalmap_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( 0.0, 0.0, 0.0, opacity );
	#include <clipping_planes_fragment>
	#include <logdepthbuf_fragment>
	#include <normal_fragment_begin>
	#include <normal_fragment_maps>
	gl_FragColor = vec4( normalize( normal ) * 0.5 + 0.5, diffuseColor.a );
	#ifdef OPAQUE
		gl_FragColor.a = 1.0;
	#endif
}`,L0=`#define PHONG
varying vec3 vViewPosition;
#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <displacementmap_pars_vertex>
#include <envmap_pars_vertex>
#include <color_pars_vertex>
#include <fog_pars_vertex>
#include <normal_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <shadowmap_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	#include <color_vertex>
	#include <morphcolor_vertex>
	#include <batching_vertex>
	#include <beginnormal_vertex>
	#include <morphinstance_vertex>
	#include <morphnormal_vertex>
	#include <skinbase_vertex>
	#include <skinnormal_vertex>
	#include <defaultnormal_vertex>
	#include <normal_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <displacementmap_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	vViewPosition = - mvPosition.xyz;
	#include <worldpos_vertex>
	#include <envmap_vertex>
	#include <shadowmap_vertex>
	#include <fog_vertex>
}`,N0=`#define PHONG
uniform vec3 diffuse;
uniform vec3 emissive;
uniform vec3 specular;
uniform float shininess;
uniform float opacity;
#include <common>
#include <dithering_pars_fragment>
#include <color_pars_fragment>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <aomap_pars_fragment>
#include <lightmap_pars_fragment>
#include <emissivemap_pars_fragment>
#include <envmap_common_pars_fragment>
#include <envmap_pars_fragment>
#include <envmap_physical_pars_fragment>
#include <fog_pars_fragment>
#include <bsdfs>
#include <lights_pars_begin>
#include <normal_pars_fragment>
#include <lights_phong_pars_fragment>
#include <shadowmap_pars_fragment>
#include <bumpmap_pars_fragment>
#include <normalmap_pars_fragment>
#include <specularmap_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	ReflectedLight reflectedLight = ReflectedLight( vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ) );
	vec3 totalEmissiveRadiance = emissive;
	#include <logdepthbuf_fragment>
	#include <map_fragment>
	#include <color_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	#include <specularmap_fragment>
	#include <normal_fragment_begin>
	#include <normal_fragment_maps>
	#include <emissivemap_fragment>
	#include <lights_phong_fragment>
	#include <lights_fragment_begin>
	#include <lights_fragment_maps>
	#include <lights_fragment_end>
	#include <aomap_fragment>
	vec3 outgoingLight = reflectedLight.directDiffuse + reflectedLight.indirectDiffuse + reflectedLight.directSpecular + reflectedLight.indirectSpecular + totalEmissiveRadiance;
	#include <envmap_fragment>
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
	#include <dithering_fragment>
}`,D0=`#define STANDARD
varying vec3 vViewPosition;
#ifdef USE_TRANSMISSION
	varying vec3 vWorldPosition;
#endif
#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <displacementmap_pars_vertex>
#include <color_pars_vertex>
#include <fog_pars_vertex>
#include <normal_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <shadowmap_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	#include <color_vertex>
	#include <morphinstance_vertex>
	#include <morphcolor_vertex>
	#include <batching_vertex>
	#include <beginnormal_vertex>
	#include <morphnormal_vertex>
	#include <skinbase_vertex>
	#include <skinnormal_vertex>
	#include <defaultnormal_vertex>
	#include <normal_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <displacementmap_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	vViewPosition = - mvPosition.xyz;
	#include <worldpos_vertex>
	#include <shadowmap_vertex>
	#include <fog_vertex>
#ifdef USE_TRANSMISSION
	vWorldPosition = worldPosition.xyz;
#endif
}`,U0=`#define STANDARD
#ifdef PHYSICAL
	#define IOR
	#define USE_SPECULAR
#endif
uniform vec3 diffuse;
uniform vec3 emissive;
uniform float roughness;
uniform float metalness;
uniform float opacity;
#ifdef IOR
	uniform float ior;
#endif
#ifdef USE_SPECULAR
	uniform float specularIntensity;
	uniform vec3 specularColor;
	#ifdef USE_SPECULAR_COLORMAP
		uniform sampler2D specularColorMap;
	#endif
	#ifdef USE_SPECULAR_INTENSITYMAP
		uniform sampler2D specularIntensityMap;
	#endif
#endif
#ifdef USE_CLEARCOAT
	uniform float clearcoat;
	uniform float clearcoatRoughness;
#endif
#ifdef USE_DIFFUSE_ROUGHNESS
	uniform float diffuseRoughness;
	#ifdef USE_DIFFUSE_ROUGHNESSMAP
		uniform sampler2D diffuseRoughnessMap;
	#endif
#endif
#ifdef USE_DISPERSION
	uniform float dispersion;
#endif
#ifdef USE_RETROREFLECTION
	uniform float retroreflectivity;
#endif
#ifdef USE_IRIDESCENCE
	uniform float iridescence;
	uniform float iridescenceIOR;
	uniform float iridescenceThicknessMinimum;
	uniform float iridescenceThicknessMaximum;
#endif
#ifdef USE_SHEEN
	uniform vec3 sheenColor;
	uniform float sheenRoughness;
	#ifdef USE_SHEEN_COLORMAP
		uniform sampler2D sheenColorMap;
	#endif
	#ifdef USE_SHEEN_ROUGHNESSMAP
		uniform sampler2D sheenRoughnessMap;
	#endif
#endif
#ifdef USE_ANISOTROPY
	uniform vec2 anisotropyVector;
	#ifdef USE_ANISOTROPYMAP
		uniform sampler2D anisotropyMap;
	#endif
#endif
varying vec3 vViewPosition;
#include <common>
#include <dithering_pars_fragment>
#include <color_pars_fragment>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <aomap_pars_fragment>
#include <lightmap_pars_fragment>
#include <emissivemap_pars_fragment>
#include <iridescence_fragment>
#include <envmap_common_pars_fragment>
#include <envmap_physical_pars_fragment>
#include <fog_pars_fragment>
#include <lights_pars_begin>
#include <normal_pars_fragment>
#include <lights_physical_pars_fragment>
#include <transmission_pars_fragment>
#include <shadowmap_pars_fragment>
#include <bumpmap_pars_fragment>
#include <normalmap_pars_fragment>
#include <clearcoat_pars_fragment>
#include <iridescence_pars_fragment>
#include <roughnessmap_pars_fragment>
#include <metalnessmap_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	ReflectedLight reflectedLight = ReflectedLight( vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ) );
	vec3 totalEmissiveRadiance = emissive;
	#include <logdepthbuf_fragment>
	#include <map_fragment>
	#include <color_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	#include <roughnessmap_fragment>
	#include <metalnessmap_fragment>
	#include <normal_fragment_begin>
	#include <normal_fragment_maps>
	#include <clearcoat_normal_fragment_begin>
	#include <clearcoat_normal_fragment_maps>
	#include <emissivemap_fragment>
	#include <lights_physical_fragment>
	#include <lights_fragment_begin>
	#include <lights_fragment_maps>
	#include <lights_fragment_end>
	#include <aomap_fragment>
	vec3 totalDiffuse = reflectedLight.directDiffuse + reflectedLight.indirectDiffuse;
	vec3 totalSpecular = reflectedLight.directSpecular + reflectedLight.indirectSpecular;
	#include <transmission_fragment>
	vec3 outgoingLight = totalDiffuse + totalSpecular + totalEmissiveRadiance;
	#ifdef USE_SHEEN
 
		outgoingLight = outgoingLight + sheenSpecularDirect + sheenSpecularIndirect;
 
 	#endif
	#ifdef USE_CLEARCOAT
		float dotNVcc = saturate( dot( geometryClearcoatNormal, geometryViewDir ) );
		vec3 Fcc = F_Schlick( material.clearcoatF0, material.clearcoatF90, dotNVcc );
		outgoingLight = outgoingLight * ( 1.0 - material.clearcoat * Fcc ) + ( clearcoatSpecularDirect + clearcoatSpecularIndirect ) * material.clearcoat;
	#endif
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
	#include <dithering_fragment>
}`,F0=`#define TOON
varying vec3 vViewPosition;
#include <common>
#include <batching_pars_vertex>
#include <uv_pars_vertex>
#include <displacementmap_pars_vertex>
#include <color_pars_vertex>
#include <fog_pars_vertex>
#include <normal_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <shadowmap_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	#include <color_vertex>
	#include <morphinstance_vertex>
	#include <morphcolor_vertex>
	#include <batching_vertex>
	#include <beginnormal_vertex>
	#include <morphnormal_vertex>
	#include <skinbase_vertex>
	#include <skinnormal_vertex>
	#include <defaultnormal_vertex>
	#include <normal_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <displacementmap_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	vViewPosition = - mvPosition.xyz;
	#include <worldpos_vertex>
	#include <shadowmap_vertex>
	#include <fog_vertex>
}`,O0=`#define TOON
uniform vec3 diffuse;
uniform vec3 emissive;
uniform float opacity;
#include <common>
#include <dithering_pars_fragment>
#include <color_pars_fragment>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <aomap_pars_fragment>
#include <lightmap_pars_fragment>
#include <emissivemap_pars_fragment>
#include <gradientmap_pars_fragment>
#include <fog_pars_fragment>
#include <bsdfs>
#include <lights_pars_begin>
#include <normal_pars_fragment>
#include <lights_toon_pars_fragment>
#include <shadowmap_pars_fragment>
#include <bumpmap_pars_fragment>
#include <normalmap_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	ReflectedLight reflectedLight = ReflectedLight( vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ), vec3( 0.0 ) );
	vec3 totalEmissiveRadiance = emissive;
	#include <logdepthbuf_fragment>
	#include <map_fragment>
	#include <color_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	#include <normal_fragment_begin>
	#include <normal_fragment_maps>
	#include <emissivemap_fragment>
	#include <lights_toon_fragment>
	#include <lights_fragment_begin>
	#include <lights_fragment_maps>
	#include <lights_fragment_end>
	#include <aomap_fragment>
	vec3 outgoingLight = reflectedLight.directDiffuse + reflectedLight.indirectDiffuse + totalEmissiveRadiance;
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
	#include <dithering_fragment>
}`,B0=`uniform float size;
uniform float scale;
#include <common>
#include <color_pars_vertex>
#include <fog_pars_vertex>
#include <morphtarget_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
#ifdef USE_POINTS_UV
	varying vec2 vUv;
	uniform mat3 uvTransform;
#endif
void main() {
	#ifdef USE_POINTS_UV
		vUv = ( uvTransform * vec3( uv, 1 ) ).xy;
	#endif
	#include <color_vertex>
	#include <morphinstance_vertex>
	#include <morphcolor_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <project_vertex>
	gl_PointSize = size;
	#ifdef USE_SIZEATTENUATION
		bool isPerspective = isPerspectiveMatrix( projectionMatrix );
		if ( isPerspective ) gl_PointSize *= ( scale / - mvPosition.z );
	#endif
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	#include <worldpos_vertex>
	#include <fog_vertex>
}`,z0=`uniform vec3 diffuse;
uniform float opacity;
#include <common>
#include <color_pars_fragment>
#include <map_particle_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <fog_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	vec3 outgoingLight = vec3( 0.0 );
	#include <logdepthbuf_fragment>
	#include <map_particle_fragment>
	#include <color_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	outgoingLight = diffuseColor.rgb;
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
}`,k0=`#include <common>
#include <batching_pars_vertex>
#include <fog_pars_vertex>
#include <morphtarget_pars_vertex>
#include <skinning_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <shadowmap_pars_vertex>
void main() {
	#include <batching_vertex>
	#include <beginnormal_vertex>
	#include <morphinstance_vertex>
	#include <morphnormal_vertex>
	#include <skinbase_vertex>
	#include <skinnormal_vertex>
	#include <defaultnormal_vertex>
	#include <begin_vertex>
	#include <morphtarget_vertex>
	#include <skinning_vertex>
	#include <project_vertex>
	#include <logdepthbuf_vertex>
	#include <worldpos_vertex>
	#include <shadowmap_vertex>
	#include <fog_vertex>
}`,G0=`uniform vec3 color;
uniform float opacity;
#include <common>
#include <fog_pars_fragment>
#include <bsdfs>
#include <lights_pars_begin>
#include <logdepthbuf_pars_fragment>
#include <shadowmap_pars_fragment>
#include <shadowmask_pars_fragment>
void main() {
	#include <logdepthbuf_fragment>
	gl_FragColor = vec4( color, opacity * ( 1.0 - getShadowMask() ) );
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
	#include <premultiplied_alpha_fragment>
}`,H0=`uniform float rotation;
uniform vec2 center;
#include <common>
#include <uv_pars_vertex>
#include <fog_pars_vertex>
#include <logdepthbuf_pars_vertex>
#include <clipping_planes_pars_vertex>
void main() {
	#include <uv_vertex>
	vec4 mvPosition = modelViewMatrix[ 3 ];
	vec2 scale = vec2( length( modelMatrix[ 0 ].xyz ), length( modelMatrix[ 1 ].xyz ) );
	#ifndef USE_SIZEATTENUATION
		bool isPerspective = isPerspectiveMatrix( projectionMatrix );
		if ( isPerspective ) scale *= - mvPosition.z;
	#endif
	vec2 alignedPosition = ( position.xy - ( center - vec2( 0.5 ) ) ) * scale;
	vec2 rotatedPosition;
	rotatedPosition.x = cos( rotation ) * alignedPosition.x - sin( rotation ) * alignedPosition.y;
	rotatedPosition.y = sin( rotation ) * alignedPosition.x + cos( rotation ) * alignedPosition.y;
	mvPosition.xy += rotatedPosition;
	gl_Position = projectionMatrix * mvPosition;
	#include <logdepthbuf_vertex>
	#include <clipping_planes_vertex>
	#include <fog_vertex>
}`,V0=`uniform vec3 diffuse;
uniform float opacity;
#include <common>
#include <uv_pars_fragment>
#include <map_pars_fragment>
#include <alphamap_pars_fragment>
#include <alphatest_pars_fragment>
#include <alphahash_pars_fragment>
#include <fog_pars_fragment>
#include <logdepthbuf_pars_fragment>
#include <clipping_planes_pars_fragment>
void main() {
	vec4 diffuseColor = vec4( diffuse, opacity );
	#include <clipping_planes_fragment>
	vec3 outgoingLight = vec3( 0.0 );
	#include <logdepthbuf_fragment>
	#include <map_fragment>
	#include <alphamap_fragment>
	#include <alphatest_fragment>
	#include <alphahash_fragment>
	outgoingLight = diffuseColor.rgb;
	#include <opaque_fragment>
	#include <tonemapping_fragment>
	#include <colorspace_fragment>
	#include <fog_fragment>
}`,ue={alphahash_fragment:um,alphahash_pars_fragment:dm,alphamap_fragment:fm,alphamap_pars_fragment:pm,alphatest_fragment:mm,alphatest_pars_fragment:gm,aomap_fragment:_m,aomap_pars_fragment:xm,batching_pars_vertex:vm,batching_vertex:ym,begin_vertex:Mm,beginnormal_vertex:Sm,bsdfs:bm,iridescence_fragment:Em,bumpmap_pars_fragment:Tm,clipping_planes_fragment:wm,clipping_planes_pars_fragment:Am,clipping_planes_pars_vertex:Rm,clipping_planes_vertex:Cm,color_fragment:Im,color_pars_fragment:Pm,color_pars_vertex:Lm,color_vertex:Nm,common:Dm,defaultnormal_vertex:Um,displacementmap_pars_vertex:Fm,displacementmap_vertex:Om,emissivemap_fragment:Bm,emissivemap_pars_fragment:zm,colorspace_fragment:km,colorspace_pars_fragment:Gm,envmap_fragment:Hm,envmap_common_pars_fragment:Vm,envmap_pars_fragment:Wm,envmap_pars_vertex:Xm,envmap_physical_pars_fragment:ng,envmap_vertex:qm,fog_vertex:Ym,fog_pars_vertex:Zm,fog_fragment:Jm,fog_pars_fragment:$m,gradientmap_pars_fragment:Km,lightmap_pars_fragment:Qm,lights_lambert_fragment:jm,lights_lambert_pars_fragment:tg,lights_pars_begin:eg,lights_toon_fragment:ig,lights_toon_pars_fragment:sg,lights_phong_fragment:rg,lights_phong_pars_fragment:ag,lights_physical_fragment:og,lights_physical_pars_fragment:lg,lights_fragment_begin:cg,lights_fragment_maps:hg,lights_fragment_end:ug,lightprobes_pars_fragment:dg,logdepthbuf_fragment:fg,logdepthbuf_pars_fragment:pg,logdepthbuf_pars_vertex:mg,logdepthbuf_vertex:gg,map_fragment:_g,map_pars_fragment:xg,map_particle_fragment:vg,map_particle_pars_fragment:yg,metalnessmap_fragment:Mg,metalnessmap_pars_fragment:Sg,morphinstance_vertex:bg,morphcolor_vertex:Eg,morphnormal_vertex:Tg,morphtarget_pars_vertex:wg,morphtarget_vertex:Ag,normal_fragment_begin:Rg,normal_fragment_maps:Cg,normal_pars_fragment:Ig,normal_pars_vertex:Pg,normal_vertex:Lg,normalmap_pars_fragment:Ng,clearcoat_normal_fragment_begin:Dg,clearcoat_normal_fragment_maps:Ug,clearcoat_pars_fragment:Fg,iridescence_pars_fragment:Og,opaque_fragment:Bg,packing:zg,premultiplied_alpha_fragment:kg,project_vertex:Gg,dithering_fragment:Hg,dithering_pars_fragment:Vg,roughnessmap_fragment:Wg,roughnessmap_pars_fragment:Xg,shadowmap_pars_fragment:qg,shadowmap_pars_vertex:Yg,shadowmap_vertex:Zg,shadowmask_pars_fragment:Jg,skinbase_vertex:$g,skinning_pars_vertex:Kg,skinning_vertex:Qg,skinnormal_vertex:jg,specularmap_fragment:t0,specularmap_pars_fragment:e0,tonemapping_fragment:n0,tonemapping_pars_fragment:i0,transmission_fragment:s0,transmission_pars_fragment:r0,uv_pars_fragment:a0,uv_pars_vertex:o0,uv_vertex:l0,worldpos_vertex:c0,background_vert:h0,background_frag:u0,backgroundCube_vert:d0,backgroundCube_frag:f0,cube_vert:p0,cube_frag:m0,depth_vert:g0,depth_frag:_0,distance_vert:x0,distance_frag:v0,equirect_vert:y0,equirect_frag:M0,linedashed_vert:S0,linedashed_frag:b0,meshbasic_vert:E0,meshbasic_frag:T0,meshlambert_vert:w0,meshlambert_frag:A0,meshmatcap_vert:R0,meshmatcap_frag:C0,meshnormal_vert:I0,meshnormal_frag:P0,meshphong_vert:L0,meshphong_frag:N0,meshphysical_vert:D0,meshphysical_frag:U0,meshtoon_vert:F0,meshtoon_frag:O0,points_vert:B0,points_frag:z0,shadow_vert:k0,shadow_frag:G0,sprite_vert:H0,sprite_frag:V0},Dt={common:{diffuse:{value:new ae(16777215)},opacity:{value:1},map:{value:null},mapTransform:{value:new oe},alphaMap:{value:null},alphaMapTransform:{value:new oe},alphaTest:{value:0}},specularmap:{specularMap:{value:null},specularMapTransform:{value:new oe}},envmap:{envMap:{value:null},envMapRotation:{value:new oe},reflectivity:{value:1},ior:{value:1.5},refractionRatio:{value:.98},dfgLUT:{value:null}},aomap:{aoMap:{value:null},aoMapIntensity:{value:1},aoMapTransform:{value:new oe}},lightmap:{lightMap:{value:null},lightMapIntensity:{value:1},lightMapTransform:{value:new oe}},bumpmap:{bumpMap:{value:null},bumpMapTransform:{value:new oe},bumpScale:{value:1}},normalmap:{normalMap:{value:null},normalMapTransform:{value:new oe},normalScale:{value:new bt(1,1)}},displacementmap:{displacementMap:{value:null},displacementMapTransform:{value:new oe},displacementScale:{value:1},displacementBias:{value:0}},emissivemap:{emissiveMap:{value:null},emissiveMapTransform:{value:new oe}},metalnessmap:{metalnessMap:{value:null},metalnessMapTransform:{value:new oe}},roughnessmap:{roughnessMap:{value:null},roughnessMapTransform:{value:new oe}},gradientmap:{gradientMap:{value:null}},fog:{fogDensity:{value:25e-5},fogNear:{value:1},fogFar:{value:2e3},fogColor:{value:new ae(16777215)}},lights:{ambientLightColor:{value:[]},lightProbe:{value:[]},sunLights:{value:[],properties:{direction:{},color:{}}},sunLightShadows:{value:[],properties:{shadowIntensity:1,shadowBias:{},shadowNormalBias:{},shadowRadius:{},shadowMapSize:{}}},sunShadowMatrix:{value:[]},sunShadowCascade:{value:[]},directionalLights:{value:[],properties:{direction:{},color:{}}},directionalLightShadows:{value:[],properties:{shadowIntensity:1,shadowBias:{},shadowNormalBias:{},shadowRadius:{},shadowMapSize:{}}},directionalShadowMatrix:{value:[]},spotLights:{value:[],properties:{color:{},position:{},direction:{},distance:{},coneCos:{},penumbraCos:{},decay:{}}},spotLightShadows:{value:[],properties:{shadowIntensity:1,shadowBias:{},shadowNormalBias:{},shadowRadius:{},shadowMapSize:{}}},spotLightMap:{value:[]},spotLightMatrix:{value:[]},pointLights:{value:[],properties:{color:{},position:{},decay:{},distance:{}}},pointLightShadows:{value:[],properties:{shadowIntensity:1,shadowBias:{},shadowNormalBias:{},shadowRadius:{},shadowMapSize:{},shadowCameraNear:{},shadowCameraFar:{}}},pointShadowMatrix:{value:[]},hemisphereLights:{value:[],properties:{direction:{},skyColor:{},groundColor:{}}},rectAreaLights:{value:[],properties:{color:{},position:{},width:{},height:{}}},ltc_1:{value:null},ltc_2:{value:null},probesSH:{value:[]},probesMin:{value:[]},probesMax:{value:[]},probesResolution:{value:[]}},points:{diffuse:{value:new ae(16777215)},opacity:{value:1},size:{value:1},scale:{value:1},map:{value:null},alphaMap:{value:null},alphaMapTransform:{value:new oe},alphaTest:{value:0},uvTransform:{value:new oe}},sprite:{diffuse:{value:new ae(16777215)},opacity:{value:1},center:{value:new bt(.5,.5)},rotation:{value:0},map:{value:null},mapTransform:{value:new oe},alphaMap:{value:null},alphaMapTransform:{value:new oe},alphaTest:{value:0}}},_i={basic:{uniforms:vn([Dt.common,Dt.specularmap,Dt.envmap,Dt.aomap,Dt.lightmap,Dt.fog]),vertexShader:ue.meshbasic_vert,fragmentShader:ue.meshbasic_frag},lambert:{uniforms:vn([Dt.common,Dt.specularmap,Dt.envmap,Dt.aomap,Dt.lightmap,Dt.emissivemap,Dt.bumpmap,Dt.normalmap,Dt.displacementmap,Dt.fog,Dt.lights,{emissive:{value:new ae(0)},envMapIntensity:{value:1}}]),vertexShader:ue.meshlambert_vert,fragmentShader:ue.meshlambert_frag},phong:{uniforms:vn([Dt.common,Dt.specularmap,Dt.envmap,Dt.aomap,Dt.lightmap,Dt.emissivemap,Dt.bumpmap,Dt.normalmap,Dt.displacementmap,Dt.fog,Dt.lights,{emissive:{value:new ae(0)},specular:{value:new ae(1118481)},shininess:{value:30},envMapIntensity:{value:1}}]),vertexShader:ue.meshphong_vert,fragmentShader:ue.meshphong_frag},standard:{uniforms:vn([Dt.common,Dt.envmap,Dt.aomap,Dt.lightmap,Dt.emissivemap,Dt.bumpmap,Dt.normalmap,Dt.displacementmap,Dt.roughnessmap,Dt.metalnessmap,Dt.fog,Dt.lights,{emissive:{value:new ae(0)},roughness:{value:1},metalness:{value:0},envMapIntensity:{value:1}}]),vertexShader:ue.meshphysical_vert,fragmentShader:ue.meshphysical_frag},toon:{uniforms:vn([Dt.common,Dt.aomap,Dt.lightmap,Dt.emissivemap,Dt.bumpmap,Dt.normalmap,Dt.displacementmap,Dt.gradientmap,Dt.fog,Dt.lights,{emissive:{value:new ae(0)}}]),vertexShader:ue.meshtoon_vert,fragmentShader:ue.meshtoon_frag},matcap:{uniforms:vn([Dt.common,Dt.bumpmap,Dt.normalmap,Dt.displacementmap,Dt.fog,{matcap:{value:null}}]),vertexShader:ue.meshmatcap_vert,fragmentShader:ue.meshmatcap_frag},points:{uniforms:vn([Dt.points,Dt.fog]),vertexShader:ue.points_vert,fragmentShader:ue.points_frag},dashed:{uniforms:vn([Dt.common,Dt.fog,{scale:{value:1},dashSize:{value:1},totalSize:{value:2}}]),vertexShader:ue.linedashed_vert,fragmentShader:ue.linedashed_frag},depth:{uniforms:vn([Dt.common,Dt.displacementmap]),vertexShader:ue.depth_vert,fragmentShader:ue.depth_frag},normal:{uniforms:vn([Dt.common,Dt.bumpmap,Dt.normalmap,Dt.displacementmap,{opacity:{value:1}}]),vertexShader:ue.meshnormal_vert,fragmentShader:ue.meshnormal_frag},sprite:{uniforms:vn([Dt.sprite,Dt.fog]),vertexShader:ue.sprite_vert,fragmentShader:ue.sprite_frag},background:{uniforms:{uvTransform:{value:new oe},t2D:{value:null},backgroundIntensity:{value:1}},vertexShader:ue.background_vert,fragmentShader:ue.background_frag},backgroundCube:{uniforms:{envMap:{value:null},backgroundBlurriness:{value:0},backgroundIntensity:{value:1},backgroundRotation:{value:new oe}},vertexShader:ue.backgroundCube_vert,fragmentShader:ue.backgroundCube_frag},cube:{uniforms:{tCube:{value:null},tFlip:{value:-1},opacity:{value:1}},vertexShader:ue.cube_vert,fragmentShader:ue.cube_frag},equirect:{uniforms:{tEquirect:{value:null}},vertexShader:ue.equirect_vert,fragmentShader:ue.equirect_frag},distance:{uniforms:vn([Dt.common,Dt.displacementmap,{referencePosition:{value:new B},nearDistance:{value:1},farDistance:{value:1e3}}]),vertexShader:ue.distance_vert,fragmentShader:ue.distance_frag},shadow:{uniforms:vn([Dt.lights,Dt.fog,{color:{value:new ae(0)},opacity:{value:1}}]),vertexShader:ue.shadow_vert,fragmentShader:ue.shadow_frag}};_i.physical={uniforms:vn([_i.standard.uniforms,{clearcoat:{value:0},clearcoatMap:{value:null},clearcoatMapTransform:{value:new oe},clearcoatNormalMap:{value:null},clearcoatNormalMapTransform:{value:new oe},clearcoatNormalScale:{value:new bt(1,1)},clearcoatRoughness:{value:0},clearcoatRoughnessMap:{value:null},clearcoatRoughnessMapTransform:{value:new oe},diffuseRoughness:{value:0},diffuseRoughnessMap:{value:null},diffuseRoughnessMapTransform:{value:new oe},dispersion:{value:0},retroreflectivity:{value:0},iridescence:{value:0},iridescenceMap:{value:null},iridescenceMapTransform:{value:new oe},iridescenceIOR:{value:1.3},iridescenceThicknessMinimum:{value:100},iridescenceThicknessMaximum:{value:400},iridescenceThicknessMap:{value:null},iridescenceThicknessMapTransform:{value:new oe},sheen:{value:0},sheenColor:{value:new ae(0)},sheenColorMap:{value:null},sheenColorMapTransform:{value:new oe},sheenRoughness:{value:1},sheenRoughnessMap:{value:null},sheenRoughnessMapTransform:{value:new oe},transmission:{value:0},transmissionMap:{value:null},transmissionMapTransform:{value:new oe},transmissionSamplerSize:{value:new bt},transmissionSamplerMap:{value:null},thickness:{value:0},thicknessMap:{value:null},thicknessMapTransform:{value:new oe},attenuationDistance:{value:0},attenuationColor:{value:new ae(0)},specularColor:{value:new ae(1,1,1)},specularColorMap:{value:null},specularColorMapTransform:{value:new oe},specularIntensity:{value:1},specularIntensityMap:{value:null},specularIntensityMapTransform:{value:new oe},anisotropyVector:{value:new bt},anisotropyMap:{value:null},anisotropyMapTransform:{value:new oe}}]),vertexShader:ue.meshphysical_vert,fragmentShader:ue.meshphysical_frag};var ro={r:0,b:0,g:0},W0=new Re,Dd=new oe;Dd.set(-1,0,0,0,1,0,0,0,1);function X0(t,e,n,i,s,r){let a=new ae(0),o=s===!0?0:1,l,c,u=null,d=0,h=null;function f(T){let w=T.isScene===!0?T.background:null;if(w&&w.isTexture){let b=T.backgroundBlurriness>0;w=e.get(w,b)}return w}function g(T){let w=!1,b=f(T);if(b===null)p(a,o);else if(b&&b.isColor)p(b,1),w=!0;let C=t.xr.getEnvironmentBlendMode();if(C==="additive")n.buffers.color.setClear(0,0,0,1,r);else if(C==="alpha-blend")n.buffers.color.setClear(0,0,0,0,r);if(t.autoClear||w)n.buffers.depth.setTest(!0),n.buffers.depth.setMask(!0),n.buffers.color.setMask(!0),t.clear(t.autoClearColor,t.autoClearDepth,t.autoClearStencil)}function S(T,w){let b=f(w);if(b&&b.isCubeTexture){if(c===void 0)c=new Ze(new qi(1,1,1),new si({name:"BackgroundCubeMaterial",uniforms:ds(_i.backgroundCube.uniforms),vertexShader:_i.backgroundCube.vertexShader,fragmentShader:_i.backgroundCube.fragmentShader,side:xn,depthTest:!1,depthWrite:!1,fog:!1,allowOverride:!1})),c.geometry.deleteAttribute("normal"),c.geometry.deleteAttribute("uv"),c.onBeforeRender=function(C,D,_){this.matrixWorld.copyPosition(_.matrixWorld)},Object.defineProperty(c.material,"envMap",{get:function(){return this.uniforms.envMap.value}}),i.update(c);if(c.material.uniforms.envMap.value=b,c.material.uniforms.backgroundBlurriness.value=w.backgroundBlurriness,c.material.uniforms.backgroundIntensity.value=w.backgroundIntensity,c.material.uniforms.backgroundRotation.value.setFromMatrix4(W0.makeRotationFromEuler(w.backgroundRotation)).transpose(),b.isRenderTargetTexture===!1)c.material.uniforms.backgroundRotation.value.premultiply(Dd);if(c.material.toneMapped=Se.getTransfer(b.colorSpace)!==Fe,u!==b||d!==b.version||h!==t.toneMapping)c.material.needsUpdate=!0,u=b,d=b.version,h=t.toneMapping;c.layers.enableAll(),T.unshift(c,c.geometry,c.material,0,0,null)}else if(b&&b.isTexture){if(l===void 0)l=new Ze(new us(2,2),new si({name:"BackgroundMaterial",uniforms:ds(_i.background.uniforms),vertexShader:_i.background.vertexShader,fragmentShader:_i.background.fragmentShader,side:Gs,depthTest:!1,depthWrite:!1,fog:!1,allowOverride:!1})),l.geometry.deleteAttribute("normal"),Object.defineProperty(l.material,"map",{get:function(){return this.uniforms.t2D.value}}),i.update(l);if(l.material.uniforms.t2D.value=b,l.material.uniforms.backgroundIntensity.value=w.backgroundIntensity,l.material.toneMapped=Se.getTransfer(b.colorSpace)!==Fe,b.matrixAutoUpdate===!0)b.updateMatrix();if(l.material.uniforms.uvTransform.value.copy(b.matrix),u!==b||d!==b.version||h!==t.toneMapping)l.material.needsUpdate=!0,u=b,d=b.version,h=t.toneMapping;l.layers.enableAll(),T.unshift(l,l.geometry,l.material,0,0,null)}}function p(T,w){T.getRGB(ro,yc(t)),n.buffers.color.setClear(ro.r,ro.g,ro.b,w,r)}function m(){if(c!==void 0)c.geometry.dispose(),c.material.dispose(),c=void 0;if(l!==void 0)l.geometry.dispose(),l.material.dispose(),l=void 0}return{getClearColor:function(){return a},setClearColor:function(T,w=1){a.set(T),o=w,p(a,o)},getClearAlpha:function(){return o},setClearAlpha:function(T){o=T,p(a,o)},render:g,addToRenderList:S,dispose:m}}function q0(t,e){let n=t.getParameter(t.MAX_VERTEX_ATTRIBS),i={},s=h(null),r=s,a=!1;function o(N,W,rt,I,Y){let j=!1,k=d(N,I,rt,W);if(r!==k)r=k,c(r.object);if(j=f(N,I,rt,Y),j)g(N,I,rt,Y);if(Y!==null)e.update(Y,t.ELEMENT_ARRAY_BUFFER);if(j||a){if(a=!1,b(N,W,rt,I),Y!==null)t.bindBuffer(t.ELEMENT_ARRAY_BUFFER,e.get(Y).buffer)}}function l(){return t.createVertexArray()}function c(N){return t.bindVertexArray(N)}function u(N){return t.deleteVertexArray(N)}function d(N,W,rt,I){let Y=I.wireframe===!0,j=i[W.id];if(j===void 0)j={},i[W.id]=j;let k=N.isInstancedMesh===!0?N.id:0,J=j[k];if(J===void 0)J={},j[k]=J;let nt=J[rt.id];if(nt===void 0)nt={},J[rt.id]=nt;let ot=nt[Y];if(ot===void 0)ot=h(l()),nt[Y]=ot;return ot}function h(N){let W=[],rt=[],I=[];for(let Y=0;Y<n;Y++)W[Y]=0,rt[Y]=0,I[Y]=0;return{geometry:null,program:null,wireframe:!1,newAttributes:W,enabledAttributes:rt,attributeDivisors:I,object:N,attributes:{},index:null}}function f(N,W,rt,I){let Y=r.attributes,j=W.attributes,k=0,J=rt.getAttributes();for(let nt in J)if(J[nt].location>=0){let pt=Y[nt],Ft=j[nt];if(Ft===void 0){if(nt==="instanceMatrix"&&N.instanceMatrix)Ft=N.instanceMatrix;if(nt==="instanceColor"&&N.instanceColor)Ft=N.instanceColor}if(pt===void 0)return!0;if(pt.attribute!==Ft)return!0;if(Ft&&pt.data!==Ft.data)return!0;k++}if(r.attributesNum!==k)return!0;if(r.index!==I)return!0;return!1}function g(N,W,rt,I){let Y={},j=W.attributes,k=0,J=rt.getAttributes();for(let nt in J)if(J[nt].location>=0){let pt=j[nt];if(pt===void 0){if(nt==="instanceMatrix"&&N.instanceMatrix)pt=N.instanceMatrix;if(nt==="instanceColor"&&N.instanceColor)pt=N.instanceColor}let Ft={};if(Ft.attribute=pt,pt&&pt.data)Ft.data=pt.data;Y[nt]=Ft,k++}r.attributes=Y,r.attributesNum=k,r.index=I}function S(){let N=r.newAttributes;for(let W=0,rt=N.length;W<rt;W++)N[W]=0}function p(N){m(N,0)}function m(N,W){let rt=r.newAttributes,I=r.enabledAttributes,Y=r.attributeDivisors;if(rt[N]=1,I[N]===0)t.enableVertexAttribArray(N),I[N]=1;if(Y[N]!==W)t.vertexAttribDivisor(N,W),Y[N]=W}function T(){let N=r.newAttributes,W=r.enabledAttributes;for(let rt=0,I=W.length;rt<I;rt++)if(W[rt]!==N[rt])t.disableVertexAttribArray(rt),W[rt]=0}function w(N,W,rt,I,Y,j,k){if(k===!0)t.vertexAttribIPointer(N,W,rt,Y,j);else t.vertexAttribPointer(N,W,rt,I,Y,j)}function b(N,W,rt,I){S();let Y=I.attributes,j=rt.getAttributes(),k=W.defaultAttributeValues;for(let J in j){let nt=j[J];if(nt.location>=0){let ot=Y[J];if(ot===void 0){if(J==="instanceMatrix"&&N.instanceMatrix)ot=N.instanceMatrix;if(J==="instanceColor"&&N.instanceColor)ot=N.instanceColor}if(ot!==void 0){let pt=ot.normalized,Ft=ot.itemSize,ct=e.get(ot);if(ct===void 0)continue;let{buffer:mt,type:Bt,bytesPerElement:$t}=ct,Yt=Bt===t.INT||Bt===t.UNSIGNED_INT||ot.gpuType===xl;if(ot.isInterleavedBufferAttribute){let Ut=ot.data,xe=Ut.isInterleavedBuffer===!0?Ut.stride:Ut.itemSize,le=ot.offset;if(Ut.isInstancedInterleavedBuffer||Ut.isInstancedBufferAttribute){for(let Kt=0;Kt<nt.locationSize;Kt++)m(nt.location+Kt,Ut.meshPerAttribute);if(N.isInstancedMesh!==!0&&I._maxInstanceCount===void 0)I._maxInstanceCount=Ut.meshPerAttribute*Ut.count}else for(let Kt=0;Kt<nt.locationSize;Kt++)p(nt.location+Kt);t.bindBuffer(t.ARRAY_BUFFER,mt);for(let Kt=0;Kt<nt.locationSize;Kt++)w(nt.location+Kt,Ft/nt.locationSize,Bt,pt,xe*$t,(le+Ft/nt.locationSize*Kt)*$t,Yt)}else{if(ot.isInstancedBufferAttribute){for(let Ut=0;Ut<nt.locationSize;Ut++)m(nt.location+Ut,ot.meshPerAttribute);if(N.isInstancedMesh!==!0&&I._maxInstanceCount===void 0)I._maxInstanceCount=ot.meshPerAttribute*ot.count}else for(let Ut=0;Ut<nt.locationSize;Ut++)p(nt.location+Ut);t.bindBuffer(t.ARRAY_BUFFER,mt);for(let Ut=0;Ut<nt.locationSize;Ut++)w(nt.location+Ut,Ft/nt.locationSize,Bt,pt,Ft*$t,Ft/nt.locationSize*Ut*$t,Yt)}}else if(k!==void 0){let pt=k[J];if(pt!==void 0)switch(pt.length){case 2:t.vertexAttrib2fv(nt.location,pt);break;case 3:t.vertexAttrib3fv(nt.location,pt);break;case 4:t.vertexAttrib4fv(nt.location,pt);break;default:t.vertexAttrib1fv(nt.location,pt)}}}}T()}function C(){P();for(let N in i){let W=i[N];for(let rt in W){let I=W[rt];for(let Y in I){let j=I[Y];for(let k in j)u(j[k].object),delete j[k];delete I[Y]}}delete i[N]}}function D(N){if(i[N.id]===void 0)return;let W=i[N.id];for(let rt in W){let I=W[rt];for(let Y in I){let j=I[Y];for(let k in j)u(j[k].object),delete j[k];delete I[Y]}}delete i[N.id]}function _(N){for(let W in i){let rt=i[W];for(let I in rt){let Y=rt[I];if(Y[N.id]===void 0)continue;let j=Y[N.id];for(let k in j)u(j[k].object),delete j[k];delete Y[N.id]}}}function M(N){for(let W in i){let rt=i[W],I=N.isInstancedMesh===!0?N.id:0,Y=rt[I];if(Y===void 0)continue;for(let j in Y){let k=Y[j];for(let J in k)u(k[J].object),delete k[J];delete Y[j]}if(delete rt[I],Object.keys(rt).length===0)delete i[W]}}function P(){if(V(),a=!0,r===s)return;r=s,c(r.object)}function V(){s.geometry=null,s.program=null,s.wireframe=!1}return{setup:o,reset:P,resetDefaultState:V,dispose:C,releaseStatesOfGeometry:D,releaseStatesOfObject:M,releaseStatesOfProgram:_,initAttributes:S,enableAttribute:p,disableUnusedAttributes:T}}function Y0(t,e,n){let i;function s(l){i=l}function r(l,c){t.drawArrays(i,l,c),n.update(c,i,1)}function a(l,c,u){if(u===0)return;t.drawArraysInstanced(i,l,c,u),n.update(c,i,u)}function o(l,c,u){if(u===0)return;e.get("WEBGL_multi_draw").multiDrawArraysWEBGL(i,l,0,c,0,u);let h=0;for(let f=0;f<u;f++)h+=c[f];n.update(h,i,1)}this.setMode=s,this.render=r,this.renderInstances=a,this.renderMultiDraw=o}function Z0(t,e,n,i){let s;function r(){if(s!==void 0)return s;if(e.has("EXT_texture_filter_anisotropic")===!0){let _=e.get("EXT_texture_filter_anisotropic");s=t.getParameter(_.MAX_TEXTURE_MAX_ANISOTROPY_EXT)}else s=0;return s}function a(_){if(_!==Ri&&i.convert(_)!==t.getParameter(t.IMPLEMENTATION_COLOR_READ_FORMAT))return!1;return!0}function o(_){let M=_===qn&&(e.has("EXT_color_buffer_half_float")||e.has("EXT_color_buffer_float"));if(_!==ii&&_!==Ai&&!M&&i.convert(_)!==t.getParameter(t.IMPLEMENTATION_COLOR_READ_TYPE))return!1;return!0}function l(_){if(_==="highp"){if(t.getShaderPrecisionFormat(t.VERTEX_SHADER,t.HIGH_FLOAT).precision>0&&t.getShaderPrecisionFormat(t.FRAGMENT_SHADER,t.HIGH_FLOAT).precision>0)return"highp";_="mediump"}if(_==="mediump"){if(t.getShaderPrecisionFormat(t.VERTEX_SHADER,t.MEDIUM_FLOAT).precision>0&&t.getShaderPrecisionFormat(t.FRAGMENT_SHADER,t.MEDIUM_FLOAT).precision>0)return"mediump"}return"lowp"}let c=n.precision!==void 0?n.precision:"highp",u=l(c);if(u!==c)te("WebGLRenderer:",c,"not supported, using",u,"instead."),c=u;let d=n.reversedDepthBuffer===!0&&e.has("EXT_clip_control"),h=n.logarithmicDepthBuffer===!0&&d===!1;if(n.reversedDepthBuffer===!0&&d===!1)te("WebGLRenderer: Unable to use reversed depth buffer due to missing EXT_clip_control extension. Fallback to default depth buffer.");if(n.logarithmicDepthBuffer===!0&&d===!0)te("WebGLRenderer: Logarithmic depth buffer is ignored when reversed depth buffer is enabled.");let f=t.getParameter(t.MAX_TEXTURE_IMAGE_UNITS),g=t.getParameter(t.MAX_VERTEX_TEXTURE_IMAGE_UNITS),S=t.getParameter(t.MAX_TEXTURE_SIZE),p=t.getParameter(t.MAX_CUBE_MAP_TEXTURE_SIZE),m=t.getParameter(t.MAX_VERTEX_ATTRIBS),T=t.getParameter(t.MAX_VERTEX_UNIFORM_VECTORS),w=t.getParameter(t.MAX_VARYING_VECTORS),b=t.getParameter(t.MAX_FRAGMENT_UNIFORM_VECTORS),C=t.getParameter(t.MAX_SAMPLES),D=t.getParameter(t.SAMPLES);return{isWebGL2:!0,getMaxAnisotropy:r,getMaxPrecision:l,textureFormatReadable:a,textureTypeReadable:o,precision:c,logarithmicDepthBuffer:h,reversedDepthBuffer:d,maxTextures:f,maxVertexTextures:g,maxTextureSize:S,maxCubemapSize:p,maxAttributes:m,maxVertexUniforms:T,maxVaryings:w,maxFragmentUniforms:b,maxSamples:C,samples:D}}function J0(t){let e=this,n=null,i=0,s=!1,r=!1,a=new fi,o=new oe,l={value:null,needsUpdate:!1};this.uniform=l,this.numPlanes=0,this.numIntersection=0,this.init=function(d,h){let f=d.length!==0||h||i!==0||s;return s=h,i=d.length,f},this.beginShadows=function(){r=!0,u(null)},this.endShadows=function(){r=!1},this.setGlobalState=function(d,h){n=u(d,h,0)},this.setState=function(d,h,f){let{clippingPlanes:g,clipIntersection:S,clipShadows:p}=d,m=t.get(d);if(!s||g===null||g.length===0||r&&!p)if(r)u(null);else c();else{let T=r?0:i,w=T*4,b=m.clippingState||null;l.value=b,b=u(g,h,w,f);for(let C=0;C!==w;++C)b[C]=n[C];m.clippingState=b,this.numIntersection=S?this.numPlanes:0,this.numPlanes+=T}};function c(){if(l.value!==n)l.value=n,l.needsUpdate=i>0;e.numPlanes=i,e.numIntersection=0}function u(d,h,f,g){let S=d!==null?d.length:0,p=null;if(S!==0){if(p=l.value,g!==!0||p===null){let m=f+S*4,T=h.matrixWorldInverse;if(o.getNormalMatrix(T),p===null||p.length<m)p=new Float32Array(m);for(let w=0,b=f;w!==S;++w,b+=4)a.copy(d[w]).applyMatrix4(T,o),a.normal.toArray(p,b),p[b+3]=a.constant}l.value=p,l.needsUpdate=!0}return e.numPlanes=S,e.numIntersection=0,p}}class oo extends Rn{constructor(t=1,e={}){super(t,t,e),this.isWebGLCubeRenderTarget=!0;let n={width:t,height:t,depth:1},i=[n,n,n,n,n,n];this.texture=new qa(i),this._setTextureOptions(e),this.texture.isRenderTargetTexture=!0}fromEquirectangularTexture(t,e){this.texture.type=e.type,this.texture.colorSpace=e.colorSpace,this.texture.generateMipmaps=e.generateMipmaps,this.texture.minFilter=e.minFilter,this.texture.magFilter=e.magFilter;let n={uniforms:{tEquirect:{value:null}},vertexShader:`

				varying vec3 vWorldDirection;

				vec3 transformDirection( in vec3 dir, in mat4 matrix ) {

					return normalize( ( matrix * vec4( dir, 0.0 ) ).xyz );

				}

				void main() {

					vWorldDirection = transformDirection( position, modelMatrix );

					#include <begin_vertex>
					#include <project_vertex>

				}
			`,fragmentShader:`

				uniform sampler2D tEquirect;

				varying vec3 vWorldDirection;

				#include <common>

				void main() {

					vec3 direction = normalize( vWorldDirection );

					vec2 sampleUV = equirectUv( direction );

					gl_FragColor = texture2D( tEquirect, sampleUV );

				}
			`},i=new qi(5,5,5),s=new si({name:"CubemapFromEquirect",uniforms:ds(n.uniforms),vertexShader:n.vertexShader,fragmentShader:n.fragmentShader,side:xn,blending:ss});s.uniforms.tEquirect.value=e;let r=new Ze(i,s),a=e.minFilter;if(e.minFilter===Gi)e.minFilter=bn;return new Or(1,10,this).update(t,r),e.minFilter=a,r.geometry.dispose(),r.material.dispose(),this}clear(t,e=!0,n=!0,i=!0){let s=t.getRenderTarget();for(let r=0;r<6;r++)t.setRenderTarget(this,r),t.clear(e,n,i);t.setRenderTarget(s)}}var dd=256,$0=3,K0=20,Ud=256,Fd=16,Q0=3,j0=new B,t_=new ae;class Qs{constructor(t){this._renderer=t,this._cubeSize=0,this._sourceTarget=null,this._cubeCamera=new Or(1,10,null),this._boxMesh=new Ze(new qi(5,5,5),null),this._cubemapMaterial=null,this._equirectMaterial=null,this._blurMaterial=null,this._ggxMaterial=null,this._integrationMaterial=null}fromScene(t,e=0,n=.1,i=100,s={}){let{size:r=256,position:a=j0}=s,o=this._renderer;this._setSize(r);let l=this._allocateTarget(),c=this._getSourceTarget(!0);if(e>0)c.texture.mipmapsAutoUpdate=!1;let{autoClear:u,autoClearColor:d,autoClearDepth:h,autoClearStencil:f}=o,g=t.background;if(o.autoClear=!0,o.autoClearColor=!0,o.autoClearDepth=!0,o.autoClearStencil=!0,g===null)t.background=o.getClearColor(t_);let S=new Or(n,i,c);if(S.position.copy(a),S.update(o,t),o.autoClear=u,o.autoClearColor=d,o.autoClearDepth=h,o.autoClearStencil=f,t.background=g,e>0)c.texture.mipmapsAutoUpdate=!0,this._blur(l,e);return this._applyPMREM(l),l}fromEquirectangular(t,e=null){return this._fromTexture(t,e)}fromCubemap(t,e=null){return this._fromTexture(t,e)}compileCubemapShader(){if(this._cubemapMaterial===null)this._cubemapMaterial=md(),this._compileMaterial(this._cubemapMaterial)}compileEquirectangularShader(){if(this._equirectMaterial===null)this._equirectMaterial=pd(),this._compileMaterial(this._equirectMaterial)}dispose(){if(this._sourceTarget!==null)this._sourceTarget.dispose();if(this._cubemapMaterial!==null)this._cubemapMaterial.dispose();if(this._equirectMaterial!==null)this._equirectMaterial.dispose();if(this._blurMaterial!==null)this._blurMaterial.dispose();if(this._ggxMaterial!==null)this._ggxMaterial.dispose();if(this._integrationMaterial!==null)this._integrationMaterial.dispose();this._boxMesh.geometry.dispose()}static lodToRoughness(t,e){return e>0?1-Math.sqrt(1-t/e):0}_setSize(t){this._cubeSize=Math.max(dd,ju(t))}_fromTexture(t,e){if(t.mapping===Sr||t.mapping===Ws)this._setSize(t.image.length===0?dd:t.image[0].width||t.image[0].image.width);else this._setSize(t.image.width/4);let n=e||this._allocateTarget();return this._textureToCubemap(t),this._applyPMREM(n),n}_allocateTarget(){let t=this._cubeSize,e=fd(t,!1,!1),n=Math.log2(t)-$0;for(let i=0;i<=n;i++)e.texture.mipmaps.push({width:t>>i,height:t>>i});return e.texture.name="PMREM",e.texture.isPMREMTexture=!0,e}_getSourceTarget(t=!1){let e=this._cubeSize,n=this._sourceTarget;if(n===null||n.width!==e||t&&n.depthBuffer===!1){if(n!==null)n.dispose();this._sourceTarget=fd(e,!0,t)}return this._sourceTarget}_compileMaterial(t){this._boxMesh.material=t,this._renderer.compile(this._boxMesh,this._cubeCamera.children[0])}_renderCube(t,e,n){let i=this._boxMesh,s=this._cubeCamera;i.material=n,s.renderTarget=t,s.activeMipmapLevel=e;let r=t.width>>e;t.viewport.set(0,0,r,r),s.update(this._renderer,i),t.viewport.set(0,0,t.width,t.height)}_textureToCubemap(t){let e;if(t.mapping===Sr||t.mapping===Ws){if(this._cubemapMaterial===null)this._cubemapMaterial=md();e=this._cubemapMaterial,e.uniforms.flipEnvMap.value=t.isRenderTargetTexture===!1?-1:1}else{if(this._equirectMaterial===null)this._equirectMaterial=pd();e=this._equirectMaterial}e.uniforms.envMap.value=t,this._renderCube(this._getSourceTarget(),0,e)}_applyPMREM(t){if(this._ggxMaterial===null)this._ggxMaterial=e_(),this._integrationMaterial=n_();let e=this._cubeSize,n=t.texture.mipmaps.length-1,i=this._ggxMaterial.uniforms;i.envMap.value=this._sourceTarget.texture;let s=this._integrationMaterial.uniforms;s.envMap.value=this._sourceTarget.texture,s.sourceLod.value=Math.log2(e/Fd);for(let r=0;r<=n;r++){let a=Qs.lodToRoughness(r,n);if(r>n-Q0)s.roughness.value=a,this._renderCube(t,r,this._integrationMaterial);else{let o=a>0?Math.log2(e)+.5*Math.log2(6/(Ud*Math.pow(a,4)))+.5:0;i.roughness.value=a,i.lodBias.value=o,this._renderCube(t,r,this._ggxMaterial)}}}_blur(t,e){if(this._blurMaterial===null)this._blurMaterial=i_();let n=this._blurMaterial,i=n.uniforms,s=this._sourceTarget;i.sigma.value=Math.min(e,Math.PI)/Math.SQRT2,i.envMap.value=s.texture,this._renderCube(t,0,n),i.envMap.value=t.texture,this._renderCube(s,0,n)}}function fd(t,e,n){return new oo(t,{minFilter:Gi,generateMipmaps:e,type:qn,colorSpace:ec,depthBuffer:n})}function Gr(t,e,n){return new si({name:t,uniforms:e,vertexShader:ue.cube_vert,fragmentShader:n,side:xn,blending:ss,depthTest:!1,depthWrite:!1})}function e_(){return Gr("PMREMGGXConvolution",{envMap:{value:null},roughness:{value:0},lodBias:{value:0}},`

		#define GGX_SAMPLES ${Ud}u

		varying vec3 vWorldDirection;

		uniform samplerCube envMap;
		uniform float roughness;
		uniform float lodBias;

		#include <common>

		// Van der Corput radical inverse
		float radicalInverse_VdC( uint bits ) {

			bits = ( bits << 16u ) | ( bits >> 16u );
			bits = ( ( bits & 0x55555555u ) << 1u ) | ( ( bits & 0xAAAAAAAAu ) >> 1u );
			bits = ( ( bits & 0x33333333u ) << 2u ) | ( ( bits & 0xCCCCCCCCu ) >> 2u );
			bits = ( ( bits & 0x0F0F0F0Fu ) << 4u ) | ( ( bits & 0xF0F0F0F0u ) >> 4u );
			bits = ( ( bits & 0x00FF00FFu ) << 8u ) | ( ( bits & 0xFF00FF00u ) >> 8u );
			return float( bits ) * 2.3283064365386963e-10; // / 0x100000000

		}

		// Hammersley sequence
		vec2 hammersley( uint i, uint N ) {

			return vec2( float( i ) / float( N ), radicalInverse_VdC( i ) );

		}

		void main() {

			vec3 N = normalize( vWorldDirection );

			// For very low roughness, just sample the environment directly
			if ( roughness < 0.001 ) {

				gl_FragColor = vec4( textureLod( envMap, N, 0.0 ).rgb, 1.0 );
				return;

			}

			float alpha = roughness * roughness;
			float alpha2 = alpha * alpha;

			// Tangent space basis for VNDF sampling
			vec3 up = abs( N.z ) < 0.999 ? vec3( 0.0, 0.0, 1.0 ) : vec3( 1.0, 0.0, 0.0 );
			vec3 tangent = normalize( cross( up, N ) );
			vec3 bitangent = cross( N, tangent );

			vec3 prefilteredColor = vec3( 0.0 );
			float totalWeight = 0.0;

			for ( uint i = 0u; i < GGX_SAMPLES; i ++ ) {

				vec2 Xi = hammersley( i, GGX_SAMPLES );

				// With V = N, sample the reflected direction directly.
				float invQ = 1.0 / ( 1.0 - Xi.x + alpha2 * Xi.x );
				float NdotL = ( 1.0 - Xi.x - alpha2 * Xi.x ) * invQ;

				if ( NdotL > 0.0 ) {

					float phi = 2.0 * PI * Xi.y;
					float sinTheta = 2.0 * alpha * sqrt( Xi.x * ( 1.0 - Xi.x ) ) * invQ;
					vec3 L = N * NdotL + ( tangent * cos( phi ) + bitangent * sin( phi ) ) * sinTheta;

					// Match the source mip to the sample's solid angle. The terms
					// independent of the sample are precomputed in lodBias.
					float d = alpha2 * invQ;
					float lod = max( log2( d ) + lodBias, 0.0 );

					// Weight by NdotL for the split-sum approximation
					prefilteredColor += textureLod( envMap, L, lod ).rgb * NdotL;
					totalWeight += NdotL;

				}

			}

			gl_FragColor = vec4( prefilteredColor / totalWeight, 1.0 );

		}
	`)}function n_(){return Gr("PMREMGGXIntegration",{envMap:{value:null},roughness:{value:0},sourceLod:{value:0},sourceSize:{value:Fd}},`

		varying vec3 vWorldDirection;

		uniform samplerCube envMap;
		uniform float roughness;
		uniform float sourceLod;
		uniform int sourceSize;

		void main() {

			vec3 N = normalize( vWorldDirection );

			float alpha = roughness * roughness;
			float alpha2 = alpha * alpha;

			float texelSize = 2.0 / float( sourceSize );

			vec3 prefilteredColor = vec3( 0.0 );
			float totalWeight = 0.0;

			// Pair opposite texels: only the one in N's hemisphere contributes.
			for ( int face = 0; face < 3; face ++ ) {

				for ( int y = 0; y < sourceSize; y ++ ) {

					for ( int x = 0; x < sourceSize; x ++ ) {

						vec2 uv = ( vec2( x, y ) + 0.5 ) * texelSize - 1.0;
						vec3 texelDirection = face == 0 ? vec3( 1.0, uv ) : ( face == 1 ? vec3( uv.x, 1.0, uv.y ) : vec3( uv, 1.0 ) );

						float invDistance = inversesqrt( 1.0 + dot( uv, uv ) );
						float NdotL = dot( N, texelDirection );
						texelDirection *= NdotL < 0.0 ? - 1.0 : 1.0;
						NdotL = abs( NdotL ) * invDistance;

						// With V = N, NdotH squared is ( 1 + NdotL ) / 2. Common factors
						// in the GGX distribution and texel solid angle cancel when normalized.
						float d = 1.0 + alpha2 + ( alpha2 - 1.0 ) * NdotL;
						float weight = NdotL * invDistance * invDistance * invDistance / ( d * d );

						prefilteredColor += textureLod( envMap, texelDirection, sourceLod ).rgb * weight;
						totalWeight += weight;

					}

				}

			}

			gl_FragColor = vec4( prefilteredColor / totalWeight, 1.0 );

		}
	`)}function i_(){return Gr("PMREMSphericalGaussianBlur",{envMap:{value:null},sigma:{value:0}},`

		#define SAMPLES ${K0}
		#define GOLDEN_ANGLE 2.39996322973

		varying vec3 vWorldDirection;

		uniform samplerCube envMap;
		uniform float sigma;

		#include <common>

		void main() {

			vec3 outputDirection = normalize( vWorldDirection );

			vec3 up = abs( outputDirection.z ) < 0.999 ? vec3( 0.0, 0.0, 1.0 ) : vec3( 1.0, 0.0, 0.0 );
			vec3 tangent = normalize( cross( up, outputDirection ) );
			vec3 bitangent = cross( outputDirection, tangent );

			// Truncate the kernel at three standard deviations or at the antipode.
			float thetaMax = min( 3.0 * sigma, PI );
			float truncation = 1.0 - exp( - 0.5 * thetaMax * thetaMax / ( sigma * sigma ) );

			vec3 accumColor = vec3( 0.0 );
			float accumWeight = 0.0;

			for ( int i = 0; i < SAMPLES; i ++ ) {

				// Stratified inverse-CDF sampling of the Gaussian, placed on a golden-angle spiral.
				float stratum = ( float( i ) + 0.5 ) / float( SAMPLES );
				float theta = sigma * sqrt( - 2.0 * log( 1.0 - stratum * truncation ) );
				float phi = float( i ) * GOLDEN_ANGLE;

				vec3 offset = cos( phi ) * tangent + sin( phi ) * bitangent;
				vec3 sampleDirection = cos( theta ) * outputDirection + sin( theta ) * offset;

				// Correct the planar sample density to solid angle.
				float weight = sin( theta ) / theta;

				accumColor += weight * textureLod( envMap, sampleDirection, 0.0 ).rgb;
				accumWeight += weight;

			}

			gl_FragColor = vec4( accumColor / accumWeight, 1.0 );

		}
	`)}function pd(){return Gr("PMREMEquirectangularToCubemap",{envMap:{value:null}},`

		varying vec3 vWorldDirection;

		uniform sampler2D envMap;

		#include <common>

		void main() {

			// Average four subpixel samples to preserve small, bright features.
			vec3 direction = normalize( vWorldDirection );
			vec3 dx = dFdx( direction ) * 0.25;
			vec3 dy = dFdy( direction ) * 0.25;

			vec3 color = textureLod( envMap, equirectUv( normalize( direction - dx - dy ) ), 0.0 ).rgb;
			color += textureLod( envMap, equirectUv( normalize( direction + dx - dy ) ), 0.0 ).rgb;
			color += textureLod( envMap, equirectUv( normalize( direction - dx + dy ) ), 0.0 ).rgb;
			color += textureLod( envMap, equirectUv( normalize( direction + dx + dy ) ), 0.0 ).rgb;
			gl_FragColor = vec4( color * 0.25, 1.0 );

		}
	`)}function md(){return Gr("PMREMCubemapToCubemap",{envMap:{value:null},flipEnvMap:{value:-1}},`

		varying vec3 vWorldDirection;

		uniform samplerCube envMap;
		uniform float flipEnvMap;

		void main() {

			gl_FragColor = vec4( textureCube( envMap, vec3( flipEnvMap * vWorldDirection.x, vWorldDirection.yz ) ).rgb, 1.0 );

		}
	`)}function s_(t){let e=new WeakMap,n=new WeakMap,i=null;function s(h,f=!1){if(h===null||h===void 0)return null;if(f)return a(h);return r(h)}function r(h){if(h&&h.isTexture){let f=h.mapping;if(f===Ia||f===Pa)if(e.has(h)){let g=e.get(h).texture;return o(g,h.mapping)}else{let g=h.image;if(g&&g.height>0){let S=new oo(g.height);return S.fromEquirectangularTexture(t,h),e.set(h,S),h.addEventListener("dispose",c),o(S.texture,h.mapping)}else return null}}return h}function a(h){if(h&&h.isTexture&&h.isPMREMTexture!==!0){let f=h.mapping,g=f===Ia||f===Pa,S=f===Sr||f===Ws;if(g||S){let p=n.get(h),m=p!==void 0?p.texture.pmremVersion:0;if(h.isRenderTargetTexture&&h.pmremVersion!==m){if(i===null)i=new Qs(t);return p=g?i.fromEquirectangular(h,p):i.fromCubemap(h,p),p.texture.pmremVersion=h.pmremVersion,n.set(h,p),p.texture}else if(p!==void 0)return p.texture;else{let T=h.image;if(g&&T&&T.height>0||S&&T&&l(T)){if(i===null)i=new Qs(t);return p=g?i.fromEquirectangular(h):i.fromCubemap(h),p.texture.pmremVersion=h.pmremVersion,n.set(h,p),h.addEventListener("dispose",u),p.texture}else return null}}}return h}function o(h,f){if(f===Ia)h.mapping=Sr;else if(f===Pa)h.mapping=Ws;return h}function l(h){let f=0,g=6;for(let S=0;S<g;S++)if(h[S]!==void 0)f++;return f===g}function c(h){let f=h.target;f.removeEventListener("dispose",c);let g=e.get(f);if(g!==void 0)e.delete(f),g.dispose()}function u(h){let f=h.target;f.removeEventListener("dispose",u);let g=n.get(f);if(g!==void 0)n.delete(f),g.dispose()}function d(){if(e=new WeakMap,n=new WeakMap,i!==null)i.dispose(),i=null}return{get:s,dispose:d}}function r_(t){let e={};function n(i){if(e[i]!==void 0)return e[i];let s=t.getExtension(i);return e[i]=s,s}return{has:function(i){return n(i)!==null},init:function(){n("EXT_color_buffer_float"),n("WEBGL_clip_cull_distance"),n("OES_texture_float_linear"),n("EXT_color_buffer_half_float"),n("WEBGL_multisampled_render_to_texture"),n("WEBGL_render_shared_exponent")},get:function(i){let s=n(i);if(s===null)es("WebGLRenderer: "+i+" extension not supported.");return s}}}function a_(t,e,n,i){let s={},r=new WeakMap,a=new FinalizationRegistry((g)=>delete s[g]);function o(g){l(g.target)}function l(g){if(g.index!==null)e.remove(g.index);for(let p in g.attributes)e.remove(g.attributes[p]);g.removeEventListener("dispose",o),delete s[g.id],a.unregister(g);let S=r.get(g);if(S)e.remove(S),r.delete(g);if(i.releaseStatesOfGeometry(g),g.isInstancedBufferGeometry===!0)delete g._maxInstanceCount;n.memory.geometries--}function c(g,S){if(s[S.id]!==void 0)return S;return S.addEventListener("dispose",o),s[S.id]=new WeakRef(S),a.register(S,S.id,S),n.memory.geometries++,S}function u(g){let S=g.attributes;for(let p in S)e.update(S[p],t.ARRAY_BUFFER)}function d(g){let S=g.index,p=g.attributes.position,m=0;if(p===void 0)return;let T=S!==null?S.array.length:p.array.length/3-1,b=new(p.count>=65535?Va:Ha)(Math.ceil(T/3)*6,1),C=b.array;if(S!==null){let _=S.array;m=S.version;for(let M=0,P=0;M<T;M+=3){let V=_[M+0],N=_[M+1],W=_[M+2];C[P++]=V,C[P++]=N,C[P++]=N,C[P++]=W,C[P++]=W,C[P++]=V}}else{m=p.version;for(let _=0,M=0;_<T;_+=3){let P=_+0,V=_+1,N=_+2;C[M++]=P,C[M++]=V,C[M++]=V,C[M++]=N,C[M++]=N,C[M++]=P}}b.version=m;let D=r.get(g);if(D)e.remove(D);r.set(g,b)}function h(g){let S=r.get(g);if(S){let p=g.index;if(p!==null){if(S.version<p.version)d(g)}}else d(g);return r.get(g)}function f(){for(let g in s){let S=s[g].deref();if(S!==void 0)l(S)}}return{get:c,update:u,getWireframeAttribute:h,dispose:f}}function o_(t,e,n){let i;function s(d){i=d}let r,a;function o(d){r=d.type,a=d.bytesPerElement}function l(d,h){t.drawElements(i,h,r,d*a),n.update(h,i,1)}function c(d,h,f){if(f===0)return;t.drawElementsInstanced(i,h,r,d*a,f),n.update(h,i,f)}function u(d,h,f){if(f===0)return;e.get("WEBGL_multi_draw").multiDrawElementsWEBGL(i,h,0,r,d,0,f);let S=0;for(let p=0;p<f;p++)S+=h[p];n.update(S,i,1)}this.setMode=s,this.setIndex=o,this.render=l,this.renderInstances=c,this.renderMultiDraw=u}function l_(t){let e={geometries:0,textures:0},n={frame:0,calls:0,triangles:0,points:0,lines:0};function i(r,a,o){switch(n.calls++,a){case t.TRIANGLES:n.triangles+=o*(r/3);break;case t.LINES:n.lines+=o*(r/2);break;case t.LINE_STRIP:n.lines+=o*(r-1);break;case t.LINE_LOOP:n.lines+=o*r;break;case t.POINTS:n.points+=o*r;break;default:ee("WebGLInfo: Unknown draw mode:",a);break}}function s(){n.calls=0,n.triangles=0,n.points=0,n.lines=0}return{memory:e,render:n,programs:null,autoReset:!0,reset:s,update:i}}function c_(t,e,n){let i=new WeakMap,s=new Ye;function r(a,o,l){let c=a.morphTargetInfluences,u=o.morphAttributes.position||o.morphAttributes.normal||o.morphAttributes.color,d=u!==void 0?u.length:0,h=i.get(o);if(h===void 0||h.count!==d){let P=function(){_.dispose(),i.delete(o),o.removeEventListener("dispose",P)};if(h!==void 0)h.texture.dispose();let f=o.morphAttributes.position!==void 0,g=o.morphAttributes.normal!==void 0,S=o.morphAttributes.color!==void 0,p=o.morphAttributes.position||[],m=o.morphAttributes.normal||[],T=o.morphAttributes.color||[],w=0;if(f===!0)w=1;if(g===!0)w=2;if(S===!0)w=3;let b=o.attributes.position.count*w,C=1;if(b>e.maxTextureSize)C=Math.ceil(b/e.maxTextureSize),b=e.maxTextureSize;let D=new Float32Array(b*C*4*d),_=new Ga(D,b,C,d);_.type=Ai,_.needsUpdate=!0;let M=w*4;for(let V=0;V<d;V++){let N=p[V],W=m[V],rt=T[V],I=b*C*4*V;for(let Y=0;Y<N.count;Y++){let j=Y*M;if(f===!0)s.fromBufferAttribute(N,Y),D[I+j+0]=s.x,D[I+j+1]=s.y,D[I+j+2]=s.z,D[I+j+3]=0;if(g===!0)s.fromBufferAttribute(W,Y),D[I+j+4]=s.x,D[I+j+5]=s.y,D[I+j+6]=s.z,D[I+j+7]=0;if(S===!0)s.fromBufferAttribute(rt,Y),D[I+j+8]=s.x,D[I+j+9]=s.y,D[I+j+10]=s.z,D[I+j+11]=rt.itemSize===4?s.w:1}}h={count:d,texture:_,size:new bt(b,C)},i.set(o,h),o.addEventListener("dispose",P)}if(a.isInstancedMesh===!0&&a.morphTexture!==null)l.getUniforms().setValue(t,"morphTexture",a.morphTexture,n);else{let f=0;for(let S=0;S<c.length;S++)f+=c[S];let g=o.morphTargetsRelative?1:1-f;l.getUniforms().setValue(t,"morphTargetBaseInfluence",g),l.getUniforms().setValue(t,"morphTargetInfluences",c)}l.getUniforms().setValue(t,"morphTargetsTexture",h.texture,n),l.getUniforms().setValue(t,"morphTargetsTextureSize",h.size)}return{update:r}}function h_(t,e,n,i,s){let r=new WeakMap;function a(c){let u=s.render.frame,d=c.geometry,h=e.get(c,d);if(r.get(h)!==u)e.update(h),r.set(h,u);if(c.isInstancedMesh){if(c.hasEventListener("dispose",l)===!1)c.addEventListener("dispose",l);if(r.get(c)!==u){if(n.update(c.instanceMatrix,t.ARRAY_BUFFER),c.instanceColor!==null)n.update(c.instanceColor,t.ARRAY_BUFFER);r.set(c,u)}}if(c.isSkinnedMesh){let f=c.skeleton;if(r.get(f)!==u)f.update(),r.set(f,u)}return h}function o(){r=new WeakMap}function l(c){let u=c.target;if(u.removeEventListener("dispose",l),i.releaseStatesOfObject(u),n.remove(u.instanceMatrix),u.instanceColor!==null)n.remove(u.instanceColor)}return{update:a,dispose:o}}var u_={[dl]:"LINEAR_TONE_MAPPING",[fl]:"REINHARD_TONE_MAPPING",[pl]:"CINEON_TONE_MAPPING",[ml]:"ACES_FILMIC_TONE_MAPPING",[_l]:"AGX_TONE_MAPPING",[Mr]:"NEUTRAL_TONE_MAPPING",[gl]:"CUSTOM_TONE_MAPPING"};function d_(t,e,n,i,s,r){let a=new Rn(e,n,{type:t,depthBuffer:s,stencilBuffer:r,samples:i?4:0,storeMultisampledDepthBuffer:!1,storeMultisampledStencilBuffer:!1,resolveDepthBuffer:!1,resolveStencilBuffer:!1}),o=null,l=null,c=null,u=new pn;u.setAttribute("position",new en([-1,3,0,-1,-1,0,3,-1,0],3)),u.setAttribute("uv",new en([0,2,0,0,2,0],2));let d=new Mc({uniforms:{tDiffuse:{value:null}},vertexShader:`
			precision highp float;

			uniform mat4 modelViewMatrix;
			uniform mat4 projectionMatrix;

			attribute vec3 position;
			attribute vec2 uv;

			varying vec2 vUv;

			void main() {
				vUv = uv;
				gl_Position = projectionMatrix * modelViewMatrix * vec4( position, 1.0 );
			}`,fragmentShader:`
			precision highp float;

			uniform sampler2D tDiffuse;

			varying vec2 vUv;

			#include <tonemapping_pars_fragment>
			#include <colorspace_pars_fragment>

			void main() {
				gl_FragColor = texture2D( tDiffuse, vUv );

				#ifdef LINEAR_TONE_MAPPING
					gl_FragColor.rgb = LinearToneMapping( gl_FragColor.rgb );
				#elif defined( REINHARD_TONE_MAPPING )
					gl_FragColor.rgb = ReinhardToneMapping( gl_FragColor.rgb );
				#elif defined( CINEON_TONE_MAPPING )
					gl_FragColor.rgb = CineonToneMapping( gl_FragColor.rgb );
				#elif defined( ACES_FILMIC_TONE_MAPPING )
					gl_FragColor.rgb = ACESFilmicToneMapping( gl_FragColor.rgb );
				#elif defined( AGX_TONE_MAPPING )
					gl_FragColor.rgb = AgXToneMapping( gl_FragColor.rgb );
				#elif defined( NEUTRAL_TONE_MAPPING )
					gl_FragColor.rgb = NeutralToneMapping( gl_FragColor.rgb );
				#elif defined( CUSTOM_TONE_MAPPING )
					gl_FragColor.rgb = CustomToneMapping( gl_FragColor.rgb );
				#endif

				#ifdef SRGB_TRANSFER
					gl_FragColor = sRGBTransferOETF( gl_FragColor );
				#endif
			}`,depthTest:!1,depthWrite:!1}),h=new Ze(u,d),f=new Uc(-1,1,1,-1,0,1),g=null,S=null,p=!1,m,T=null,w=[],b=!1;this.setSize=function(C,D){if(a.setSize(C,D),o!==null)o.setSize(C,D);if(l!==null)l.setSize(C,D);for(let _=0;_<w.length;_++){let M=w[_];if(M.setSize)M.setSize(C,D)}},this.setEffects=function(C){w=C,b=w.length>0&&w[0].isRenderPass===!0;let{width:D,height:_}=a;if(w.length>0&&o===null)o=new Rn(D,_,{type:qn,depthBuffer:!1,stencilBuffer:!1}),l=new Rn(D,_,{type:qn,depthBuffer:!1,stencilBuffer:!1});let M=s===!0&&w.some((P)=>P.needsDepthTexture===!0);if(M!==(a.depthTexture!==null)){if(M===!0&&c===null){if(c=new Xi(D,_),r===!0)c.format=Vi,c.type=rs}a.dispose(),a.depthTexture=M?c:null,a.resolveDepthBuffer=M,a.storeMultisampledDepthBuffer=M}for(let P=0;P<w.length;P++){let V=w[P];if(V.setSize)V.setSize(D,_);if(M&&V.needsDepthTexture===!0&&V.setDepthTexture)V.setDepthTexture(c)}},this.begin=function(C,D){if(p)return!1;if(C.toneMapping===mi&&w.length===0)return!1;if(T=D,D!==null){let{width:_,height:M}=D;if(a.width!==_||a.height!==M)this.setSize(_,M)}if(b===!1)C.setRenderTarget(a);return m=C.toneMapping,C.toneMapping=mi,!0},this.hasRenderPass=function(){return b},this.end=function(C,D){C.toneMapping=m,p=!0;let _=a,M=o;for(let P=0;P<w.length;P++){let V=w[P];if(V.enabled===!1)continue;if(V.render(C,M,_,D),V.needsSwap!==!1)_=M,M=M===o?l:o}if(g!==C.outputColorSpace||S!==C.toneMapping){if(g=C.outputColorSpace,S=C.toneMapping,d.defines={},Se.getTransfer(g)===Fe)d.defines.SRGB_TRANSFER="";let P=u_[S];if(P)d.defines[P]="";d.needsUpdate=!0}d.uniforms.tDiffuse.value=_.texture,C.setRenderTarget(T),C.render(h,f),T=null,p=!1},this.isCompositing=function(){return p},this.dispose=function(){if(a.dispose(),o!==null)o.dispose();if(l!==null)l.dispose();u.dispose(),d.dispose()}}var Od=new fn,Bd=new Xi(1,1),zd=new Ya(1),kd=new Ga,Gd=new dc,Hd=new qa,gd=[],_d=[],xd=new Float32Array(16),vd=new Float32Array(9),yd=new Float32Array(4);function js(t,e,n){let i=t[0];if(i<=0||i>0)return t;let s=e*n,r=gd[s];if(r===void 0)r=new Float32Array(s),gd[s]=r;if(e!==0){i.toArray(r,0);for(let a=1,o=0;a!==e;++a)o+=n,t[a].toArray(r,o)}return r}function an(t,e){if(t.length!==e.length)return!1;for(let n=0,i=t.length;n<i;n++)if(t[n]!==e[n])return!1;return!0}function on(t,e){for(let n=0,i=e.length;n<i;n++)t[n]=e[n]}function lo(t,e){let n=_d[e];if(n===void 0)n=new Int32Array(e),_d[e]=n;for(let i=0;i!==e;++i)n[i]=t.allocateTextureUnit();return n}function f_(t,e){let n=this.cache;if(n[0]===e)return;t.uniform1f(this.addr,e),n[0]=e}function p_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y)t.uniform2f(this.addr,e.x,e.y),n[0]=e.x,n[1]=e.y}else{if(an(n,e))return;t.uniform2fv(this.addr,e),on(n,e)}}function m_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y||n[2]!==e.z)t.uniform3f(this.addr,e.x,e.y,e.z),n[0]=e.x,n[1]=e.y,n[2]=e.z}else if(e.r!==void 0){if(n[0]!==e.r||n[1]!==e.g||n[2]!==e.b)t.uniform3f(this.addr,e.r,e.g,e.b),n[0]=e.r,n[1]=e.g,n[2]=e.b}else{if(an(n,e))return;t.uniform3fv(this.addr,e),on(n,e)}}function g_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y||n[2]!==e.z||n[3]!==e.w)t.uniform4f(this.addr,e.x,e.y,e.z,e.w),n[0]=e.x,n[1]=e.y,n[2]=e.z,n[3]=e.w}else{if(an(n,e))return;t.uniform4fv(this.addr,e),on(n,e)}}function __(t,e){let n=this.cache,i=e.elements;if(i===void 0){if(an(n,e))return;t.uniformMatrix2fv(this.addr,!1,e),on(n,e)}else{if(an(n,i))return;yd.set(i),t.uniformMatrix2fv(this.addr,!1,yd),on(n,i)}}function x_(t,e){let n=this.cache,i=e.elements;if(i===void 0){if(an(n,e))return;t.uniformMatrix3fv(this.addr,!1,e),on(n,e)}else{if(an(n,i))return;vd.set(i),t.uniformMatrix3fv(this.addr,!1,vd),on(n,i)}}function v_(t,e){let n=this.cache,i=e.elements;if(i===void 0){if(an(n,e))return;t.uniformMatrix4fv(this.addr,!1,e),on(n,e)}else{if(an(n,i))return;xd.set(i),t.uniformMatrix4fv(this.addr,!1,xd),on(n,i)}}function y_(t,e){let n=this.cache;if(n[0]===e)return;t.uniform1i(this.addr,e),n[0]=e}function M_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y)t.uniform2i(this.addr,e.x,e.y),n[0]=e.x,n[1]=e.y}else{if(an(n,e))return;t.uniform2iv(this.addr,e),on(n,e)}}function S_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y||n[2]!==e.z)t.uniform3i(this.addr,e.x,e.y,e.z),n[0]=e.x,n[1]=e.y,n[2]=e.z}else{if(an(n,e))return;t.uniform3iv(this.addr,e),on(n,e)}}function b_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y||n[2]!==e.z||n[3]!==e.w)t.uniform4i(this.addr,e.x,e.y,e.z,e.w),n[0]=e.x,n[1]=e.y,n[2]=e.z,n[3]=e.w}else{if(an(n,e))return;t.uniform4iv(this.addr,e),on(n,e)}}function E_(t,e){let n=this.cache;if(n[0]===e)return;t.uniform1ui(this.addr,e),n[0]=e}function T_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y)t.uniform2ui(this.addr,e.x,e.y),n[0]=e.x,n[1]=e.y}else{if(an(n,e))return;t.uniform2uiv(this.addr,e),on(n,e)}}function w_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y||n[2]!==e.z)t.uniform3ui(this.addr,e.x,e.y,e.z),n[0]=e.x,n[1]=e.y,n[2]=e.z}else{if(an(n,e))return;t.uniform3uiv(this.addr,e),on(n,e)}}function A_(t,e){let n=this.cache;if(e.x!==void 0){if(n[0]!==e.x||n[1]!==e.y||n[2]!==e.z||n[3]!==e.w)t.uniform4ui(this.addr,e.x,e.y,e.z,e.w),n[0]=e.x,n[1]=e.y,n[2]=e.z,n[3]=e.w}else{if(an(n,e))return;t.uniform4uiv(this.addr,e),on(n,e)}}function co(t){if(t.version===0)t.compareFunction=rc,t.needsUpdate=!0;return t}function R_(t,e,n){let i=this.cache,s=n.allocateTextureUnit();if(i[0]!==s)t.uniform1i(this.addr,s),i[0]=s;let r;if(this.type===t.SAMPLER_2D_SHADOW)r=co(Bd);else r=Od;n.setTexture2D(e||r,s)}function C_(t,e,n){let i=this.cache,s=n.allocateTextureUnit();if(i[0]!==s)t.uniform1i(this.addr,s),i[0]=s;n.setTexture3D(e||Gd,s)}function I_(t,e,n){let i=this.cache,s=n.allocateTextureUnit();if(i[0]!==s)t.uniform1i(this.addr,s),i[0]=s;let r;if(this.type===t.SAMPLER_CUBE_SHADOW)r=co(zd);else r=Hd;n.setTextureCube(e||r,s)}function P_(t,e,n){let i=this.cache,s=n.allocateTextureUnit();if(i[0]!==s)t.uniform1i(this.addr,s),i[0]=s;n.setTexture2DArray(e||kd,s)}function L_(t){switch(t){case 5126:return f_;case 35664:return p_;case 35665:return m_;case 35666:return g_;case 35674:return __;case 35675:return x_;case 35676:return v_;case 5124:case 35670:return y_;case 35667:case 35671:return M_;case 35668:case 35672:return S_;case 35669:case 35673:return b_;case 5125:return E_;case 36294:return T_;case 36295:return w_;case 36296:return A_;case 35678:case 36198:case 36298:case 36306:case 35682:return R_;case 35679:case 36299:case 36307:return C_;case 35680:case 36300:case 36308:case 36293:return I_;case 36289:case 36303:case 36311:case 36292:return P_}}function N_(t,e){t.uniform1fv(this.addr,e)}function D_(t,e){let n=js(e,this.size,2);t.uniform2fv(this.addr,n)}function U_(t,e){let n=js(e,this.size,3);t.uniform3fv(this.addr,n)}function F_(t,e){let n=js(e,this.size,4);t.uniform4fv(this.addr,n)}function O_(t,e){let n=js(e,this.size,4);t.uniformMatrix2fv(this.addr,!1,n)}function B_(t,e){let n=js(e,this.size,9);t.uniformMatrix3fv(this.addr,!1,n)}function z_(t,e){let n=js(e,this.size,16);t.uniformMatrix4fv(this.addr,!1,n)}function k_(t,e){t.uniform1iv(this.addr,e)}function G_(t,e){t.uniform2iv(this.addr,e)}function H_(t,e){t.uniform3iv(this.addr,e)}function V_(t,e){t.uniform4iv(this.addr,e)}function W_(t,e){t.uniform1uiv(this.addr,e)}function X_(t,e){t.uniform2uiv(this.addr,e)}function q_(t,e){t.uniform3uiv(this.addr,e)}function Y_(t,e){t.uniform4uiv(this.addr,e)}function Z_(t,e,n){let i=this.cache,s=e.length,r=lo(n,s);if(!an(i,r))t.uniform1iv(this.addr,r),on(i,r);let a;if(this.type===t.SAMPLER_2D_SHADOW)a=co(Bd);else a=Od;for(let o=0;o!==s;++o)n.setTexture2D(e[o]||a,r[o])}function J_(t,e,n){let i=this.cache,s=e.length,r=lo(n,s);if(!an(i,r))t.uniform1iv(this.addr,r),on(i,r);for(let a=0;a!==s;++a)n.setTexture3D(e[a]||Gd,r[a])}function $_(t,e,n){let i=this.cache,s=e.length,r=lo(n,s);if(!an(i,r))t.uniform1iv(this.addr,r),on(i,r);let a;if(this.type===t.SAMPLER_CUBE_SHADOW)a=co(zd);else a=Hd;for(let o=0;o!==s;++o)n.setTextureCube(e[o]||a,r[o])}function K_(t,e,n){let i=this.cache,s=e.length,r=lo(n,s);if(!an(i,r))t.uniform1iv(this.addr,r),on(i,r);for(let a=0;a!==s;++a)n.setTexture2DArray(e[a]||kd,r[a])}function Q_(t){switch(t){case 5126:return N_;case 35664:return D_;case 35665:return U_;case 35666:return F_;case 35674:return O_;case 35675:return B_;case 35676:return z_;case 5124:case 35670:return k_;case 35667:case 35671:return G_;case 35668:case 35672:return H_;case 35669:case 35673:return V_;case 5125:return W_;case 36294:return X_;case 36295:return q_;case 36296:return Y_;case 35678:case 36198:case 36298:case 36306:case 35682:return Z_;case 35679:case 36299:case 36307:return J_;case 35680:case 36300:case 36308:case 36293:return $_;case 36289:case 36303:case 36311:case 36292:return K_}}class Vd{constructor(t,e,n){this.id=t,this.addr=n,this.cache=[],this.type=e.type,this.setValue=L_(e.type)}}class Wd{constructor(t,e,n){this.id=t,this.addr=n,this.cache=[],this.type=e.type,this.size=e.size,this.setValue=Q_(e.type)}}class Xd{constructor(t){this.id=t,this.seq=[],this.map={}}setValue(t,e,n){let i=this.seq;for(let s=0,r=i.length;s!==r;++s){let a=i[s];a.setValue(t,e[a.id],n)}}}var kc=/(\w+)(\])?(\[|\.)?/g;function Md(t,e){t.seq.push(e),t.map[e.id]=e}function j_(t,e,n){let i=t.name,s=i.length;kc.lastIndex=0;while(!0){let r=kc.exec(i),a=kc.lastIndex,o=r[1],l=r[2]==="]",c=r[3];if(l)o=o|0;if(c===void 0||c==="["&&a+2===s){Md(n,c===void 0?new Vd(o,t,e):new Wd(o,t,e));break}else{let d=n.map[o];if(d===void 0)d=new Xd(o),Md(n,d);n=d}}}class kr{constructor(t,e){this.seq=[],this.map={};let n=t.getProgramParameter(e,t.ACTIVE_UNIFORMS);for(let r=0;r<n;++r){let a=t.getActiveUniform(e,r),o=t.getUniformLocation(e,a.name);j_(a,o,this)}let i=[],s=[];for(let r of this.seq)if(r.type===t.SAMPLER_2D_SHADOW||r.type===t.SAMPLER_CUBE_SHADOW||r.type===t.SAMPLER_2D_ARRAY_SHADOW)i.push(r);else s.push(r);if(i.length>0)this.seq=i.concat(s)}setValue(t,e,n,i){let s=this.map[e];if(s!==void 0)s.setValue(t,n,i)}setOptional(t,e,n){let i=e[n];if(i!==void 0)this.setValue(t,n,i)}static upload(t,e,n,i){for(let s=0,r=e.length;s!==r;++s){let a=e[s],o=n[a.id];if(o.needsUpdate!==!1)a.setValue(t,o.value,i)}}static seqWithValue(t,e){let n=[];for(let i=0,s=t.length;i!==s;++i){let r=t[i];if(r.id in e)n.push(r)}return n}}function Sd(t,e,n){let i=t.createShader(e);return t.shaderSource(i,n),t.compileShader(i),i}var tx=37297,ex=0;function nx(t,e){let n=t.split(`
`),i=[],s=Math.max(e-6,0),r=Math.min(e+6,n.length);for(let a=s;a<r;a++){let o=a+1;i.push(`${o===e?">":" "} ${o}: ${n[a]}`)}return i.join(`
`)}var bd=new oe;function ix(t){Se._getMatrix(bd,Se.workingColorSpace,t);let e=`mat3( ${bd.elements.map((n)=>n.toFixed(4))} )`;switch(Se.getTransfer(t)){case nc:return[e,"LinearTransferOETF"];case Fe:return[e,"sRGBTransferOETF"];default:return te("WebGLProgram: Unsupported color space: ",t),[e,"LinearTransferOETF"]}}function Ed(t,e,n){let i=t.getShaderParameter(e,t.COMPILE_STATUS),r=(t.getShaderInfoLog(e)||"").trim();if(i&&r==="")return"";let a=/ERROR: 0:(\d+)/.exec(r);if(a){let o=parseInt(a[1]);return n.toUpperCase()+`

`+r+`

`+nx(t.getShaderSource(e),o)}else return r}function sx(t,e){let n=ix(e);return[`vec4 ${t}( vec4 value ) {`,`	return ${n[1]}( vec4( ${n[0]} * value.rgb, value.a ) );`,"}"].join(`
`)}var rx={[dl]:"Linear",[fl]:"Reinhard",[pl]:"Cineon",[ml]:"ACESFilmic",[_l]:"AgX",[Mr]:"Neutral",[gl]:"Custom"};function ax(t,e){let n=rx[e];if(n===void 0)return te("WebGLProgram: Unsupported toneMapping:",e),"vec3 "+t+"( vec3 color ) { return LinearToneMapping( color ); }";return"vec3 "+t+"( vec3 color ) { return "+n+"ToneMapping( color ); }"}var ao=new B;function ox(){Se.getLuminanceCoefficients(ao);let t=ao.x.toFixed(4),e=ao.y.toFixed(4),n=ao.z.toFixed(4);return["float luminance( const in vec3 rgb ) {",`	const vec3 weights = vec3( ${t}, ${e}, ${n} );`,"\treturn dot( weights, rgb );","}"].join(`
`)}function lx(t){return[t.extensionClipCullDistance?"#extension GL_ANGLE_clip_cull_distance : require":"",t.extensionMultiDraw?"#extension GL_ANGLE_multi_draw : require":""].filter(zr).join(`
`)}function cx(t){let e=[];for(let n in t){let i=t[n];if(i===!1)continue;e.push("#define "+n+" "+i)}return e.join(`
`)}function hx(t,e){let n={},i=t.getProgramParameter(e,t.ACTIVE_ATTRIBUTES);for(let s=0;s<i;s++){let r=t.getActiveAttrib(e,s),a=r.name,o=1;if(r.type===t.FLOAT_MAT2)o=2;if(r.type===t.FLOAT_MAT3)o=3;if(r.type===t.FLOAT_MAT4)o=4;n[a]={type:r.type,location:t.getAttribLocation(e,a),locationSize:o}}return n}function zr(t){return t!==""}function Td(t,e){let n=e.numSpotLightShadows+e.numSpotLightMaps-e.numSpotLightShadowsWithMaps;return t.replace(/NUM_SUN_LIGHTS/g,e.numSunLights).replace(/NUM_DIR_LIGHTS/g,e.numDirLights).replace(/NUM_SPOT_LIGHTS/g,e.numSpotLights).replace(/NUM_SPOT_LIGHT_MAPS/g,e.numSpotLightMaps).replace(/NUM_SPOT_LIGHT_COORDS/g,n).replace(/NUM_RECT_AREA_LIGHTS/g,e.numRectAreaLights).replace(/NUM_POINT_LIGHTS/g,e.numPointLights).replace(/NUM_HEMI_LIGHTS/g,e.numHemiLights).replace(/NUM_SUN_LIGHT_SHADOWS/g,e.numSunLightShadows).replace(/NUM_DIR_LIGHT_SHADOWS/g,e.numDirLightShadows).replace(/NUM_SPOT_LIGHT_SHADOWS_WITH_MAPS/g,e.numSpotLightShadowsWithMaps).replace(/NUM_SPOT_LIGHT_SHADOWS/g,e.numSpotLightShadows).replace(/NUM_POINT_LIGHT_SHADOWS/g,e.numPointLightShadows).replace(/NUM_LIGHT_PROBE_GRIDS/g,e.numLightProbeGrids)}function wd(t,e){return t.replace(/NUM_CLIPPING_PLANES/g,e.numClippingPlanes).replace(/UNION_CLIPPING_PLANES/g,e.numClippingPlanes-e.numClipIntersection)}var ux=/^[ \t]*#include +<([\w\d./]+)>/gm;function Hc(t){return t.replace(ux,dx)}function dx(t,e){let n=ue[e];if(n===void 0)throw Error("THREE.WebGLProgram: Can not resolve #include <"+e+">");return Hc(n)}var fx=/#pragma unroll_loop_start\s+for\s*\(\s*int\s+i\s*=\s*(\d+)\s*;\s*i\s*<\s*(\d+)\s*;\s*i\s*\+\+\s*\)\s*{([\s\S]+?)}\s+#pragma unroll_loop_end/g;function Ad(t){return t.replace(fx,px)}function px(t,e,n,i){let s="";for(let r=parseInt(e);r<parseInt(n);r++)s+=i.replace(/\[\s*i\s*\]/g,"[ "+r+" ]").replace(/UNROLLED_LOOP_INDEX/g,r);return s}function Rd(t){let e=`precision ${t.precision} float;
	precision ${t.precision} int;
	precision ${t.precision} sampler2D;
	precision ${t.precision} samplerCube;
	precision ${t.precision} sampler3D;
	precision ${t.precision} sampler2DArray;
	precision ${t.precision} sampler2DShadow;
	precision ${t.precision} samplerCubeShadow;
	precision ${t.precision} sampler2DArrayShadow;
	precision ${t.precision} isampler2D;
	precision ${t.precision} isampler3D;
	precision ${t.precision} isamplerCube;
	precision ${t.precision} isampler2DArray;
	precision ${t.precision} usampler2D;
	precision ${t.precision} usampler3D;
	precision ${t.precision} usamplerCube;
	precision ${t.precision} usampler2DArray;
	`;if(t.precision==="highp")e+=`
#define HIGH_PRECISION`;else if(t.precision==="mediump")e+=`
#define MEDIUM_PRECISION`;else if(t.precision==="lowp")e+=`
#define LOW_PRECISION`;return e}var mx={[vr]:"SHADOWMAP_TYPE_PCF",[ks]:"SHADOWMAP_TYPE_VSM"};function gx(t){return mx[t.shadowMapType]||"SHADOWMAP_TYPE_BASIC"}var _x={[Ws]:"ENVMAP_MODE_REFRACTION"};function xx(t){if(t.envMap===!1)return"ENVMAP_MODE_REFLECTION";return _x[t.envMapMode]||"ENVMAP_MODE_REFLECTION"}var vx={[Iu]:"ENVMAP_BLENDING_MULTIPLY",[Pu]:"ENVMAP_BLENDING_MIX",[Lu]:"ENVMAP_BLENDING_ADD"};function yx(t){if(t.envMap===!1)return"ENVMAP_BLENDING_NONE";return vx[t.combine]||"ENVMAP_BLENDING_NONE"}function Mx(t,e,n,i){let s=t.getContext(),{defines:r,vertexShader:a,fragmentShader:o}=n,l=gx(n),c=n.envMapPMREM===!0?"ENVMAP_TYPE_PMREM":"ENVMAP_TYPE_CUBE",u=xx(n),d=yx(n),h=lx(n),f=cx(r),g=s.createProgram(),S,p,m=n.glslVersion?"#version "+n.glslVersion+`
`:"";if(n.isRawShaderMaterial){if(S=["#define SHADER_TYPE "+n.shaderType,"#define SHADER_NAME "+n.shaderName,f].filter(zr).join(`
`),S.length>0)S+=`
`;if(p=["#define SHADER_TYPE "+n.shaderType,"#define SHADER_NAME "+n.shaderName,f].filter(zr).join(`
`),p.length>0)p+=`
`}else S=[Rd(n),"#define SHADER_TYPE "+n.shaderType,"#define SHADER_NAME "+n.shaderName,f,n.extensionClipCullDistance?"#define USE_CLIP_DISTANCE":"",n.batching?"#define USE_BATCHING":"",n.batchingColor?"#define USE_BATCHING_COLOR":"",n.instancing?"#define USE_INSTANCING":"",n.instancingColor?"#define USE_INSTANCING_COLOR":"",n.instancingMorph?"#define USE_INSTANCING_MORPH":"",n.useFog&&n.fog?"#define USE_FOG":"",n.useFog&&n.fogExp2?"#define FOG_EXP2":"",n.map?"#define USE_MAP":"",n.envMap?"#define USE_ENVMAP":"",n.envMap?"#define "+u:"",n.lightMap?"#define USE_LIGHTMAP":"",n.aoMap?"#define USE_AOMAP":"",n.bumpMap?"#define USE_BUMPMAP":"",n.normalMap?"#define USE_NORMALMAP":"",n.normalMapObjectSpace?"#define USE_NORMALMAP_OBJECTSPACE":"",n.normalMapTangentSpace?"#define USE_NORMALMAP_TANGENTSPACE":"",n.displacementMap?"#define USE_DISPLACEMENTMAP":"",n.emissiveMap?"#define USE_EMISSIVEMAP":"",n.anisotropy?"#define USE_ANISOTROPY":"",n.anisotropyMap?"#define USE_ANISOTROPYMAP":"",n.clearcoatMap?"#define USE_CLEARCOATMAP":"",n.clearcoatRoughnessMap?"#define USE_CLEARCOAT_ROUGHNESSMAP":"",n.clearcoatNormalMap?"#define USE_CLEARCOAT_NORMALMAP":"",n.diffuseRoughnessMap?"#define USE_DIFFUSE_ROUGHNESSMAP":"",n.iridescenceMap?"#define USE_IRIDESCENCEMAP":"",n.iridescenceThicknessMap?"#define USE_IRIDESCENCE_THICKNESSMAP":"",n.specularMap?"#define USE_SPECULARMAP":"",n.specularColorMap?"#define USE_SPECULAR_COLORMAP":"",n.specularIntensityMap?"#define USE_SPECULAR_INTENSITYMAP":"",n.roughnessMap?"#define USE_ROUGHNESSMAP":"",n.metalnessMap?"#define USE_METALNESSMAP":"",n.alphaMap?"#define USE_ALPHAMAP":"",n.alphaHash?"#define USE_ALPHAHASH":"",n.transmission?"#define USE_TRANSMISSION":"",n.transmissionMap?"#define USE_TRANSMISSIONMAP":"",n.thicknessMap?"#define USE_THICKNESSMAP":"",n.sheenColorMap?"#define USE_SHEEN_COLORMAP":"",n.sheenRoughnessMap?"#define USE_SHEEN_ROUGHNESSMAP":"",n.mapUv?"#define MAP_UV "+n.mapUv:"",n.alphaMapUv?"#define ALPHAMAP_UV "+n.alphaMapUv:"",n.lightMapUv?"#define LIGHTMAP_UV "+n.lightMapUv:"",n.aoMapUv?"#define AOMAP_UV "+n.aoMapUv:"",n.emissiveMapUv?"#define EMISSIVEMAP_UV "+n.emissiveMapUv:"",n.bumpMapUv?"#define BUMPMAP_UV "+n.bumpMapUv:"",n.normalMapUv?"#define NORMALMAP_UV "+n.normalMapUv:"",n.displacementMapUv?"#define DISPLACEMENTMAP_UV "+n.displacementMapUv:"",n.metalnessMapUv?"#define METALNESSMAP_UV "+n.metalnessMapUv:"",n.roughnessMapUv?"#define ROUGHNESSMAP_UV "+n.roughnessMapUv:"",n.anisotropyMapUv?"#define ANISOTROPYMAP_UV "+n.anisotropyMapUv:"",n.clearcoatMapUv?"#define CLEARCOATMAP_UV "+n.clearcoatMapUv:"",n.clearcoatNormalMapUv?"#define CLEARCOAT_NORMALMAP_UV "+n.clearcoatNormalMapUv:"",n.clearcoatRoughnessMapUv?"#define CLEARCOAT_ROUGHNESSMAP_UV "+n.clearcoatRoughnessMapUv:"",n.diffuseRoughnessMapUv?"#define DIFFUSE_ROUGHNESSMAP_UV "+n.diffuseRoughnessMapUv:"",n.iridescenceMapUv?"#define IRIDESCENCEMAP_UV "+n.iridescenceMapUv:"",n.iridescenceThicknessMapUv?"#define IRIDESCENCE_THICKNESSMAP_UV "+n.iridescenceThicknessMapUv:"",n.sheenColorMapUv?"#define SHEEN_COLORMAP_UV "+n.sheenColorMapUv:"",n.sheenRoughnessMapUv?"#define SHEEN_ROUGHNESSMAP_UV "+n.sheenRoughnessMapUv:"",n.specularMapUv?"#define SPECULARMAP_UV "+n.specularMapUv:"",n.specularColorMapUv?"#define SPECULAR_COLORMAP_UV "+n.specularColorMapUv:"",n.specularIntensityMapUv?"#define SPECULAR_INTENSITYMAP_UV "+n.specularIntensityMapUv:"",n.transmissionMapUv?"#define TRANSMISSIONMAP_UV "+n.transmissionMapUv:"",n.thicknessMapUv?"#define THICKNESSMAP_UV "+n.thicknessMapUv:"",n.vertexTangents&&n.flatShading===!1?"#define USE_TANGENT":"",n.vertexNormals?"#define HAS_NORMAL":"",n.vertexColors?"#define USE_COLOR":"",n.vertexAlphas?"#define USE_COLOR_ALPHA":"",n.vertexUv1s?"#define USE_UV1":"",n.vertexUv2s?"#define USE_UV2":"",n.vertexUv3s?"#define USE_UV3":"",n.pointsUvs?"#define USE_POINTS_UV":"",n.flatShading?"#define FLAT_SHADED":"",n.skinning?"#define USE_SKINNING":"",n.morphTargets?"#define USE_MORPHTARGETS":"",n.morphNormals&&n.flatShading===!1?"#define USE_MORPHNORMALS":"",n.morphColors?"#define USE_MORPHCOLORS":"",n.morphTargetsCount>0?"#define MORPHTARGETS_TEXTURE_STRIDE "+n.morphTextureStride:"",n.morphTargetsCount>0?"#define MORPHTARGETS_COUNT "+n.morphTargetsCount:"",n.doubleSided?"#define DOUBLE_SIDED":"",n.flipSided?"#define FLIP_SIDED":"",n.shadowMapEnabled?"#define USE_SHADOWMAP":"",n.shadowMapEnabled?"#define "+l:"",n.sizeAttenuation?"#define USE_SIZEATTENUATION":"",n.numLightProbes>0?"#define USE_LIGHT_PROBES":"",n.logarithmicDepthBuffer?"#define USE_LOGARITHMIC_DEPTH_BUFFER":"",n.reversedDepthBuffer?"#define USE_REVERSED_DEPTH_BUFFER":"","uniform mat4 modelMatrix;","uniform mat4 modelViewMatrix;","uniform mat4 projectionMatrix;","uniform mat4 viewMatrix;","uniform mat3 normalMatrix;","uniform vec3 cameraPosition;","uniform bool isOrthographic;","#ifdef USE_INSTANCING","\tattribute mat4 instanceMatrix;","#endif","#ifdef USE_INSTANCING_COLOR","\tattribute vec3 instanceColor;","#endif","#ifdef USE_INSTANCING_MORPH","\tuniform sampler2D morphTexture;","#endif","attribute vec3 position;","attribute vec3 normal;","attribute vec2 uv;","#ifdef USE_UV1","\tattribute vec2 uv1;","#endif","#ifdef USE_UV2","\tattribute vec2 uv2;","#endif","#ifdef USE_UV3","\tattribute vec2 uv3;","#endif","#ifdef USE_TANGENT","\tattribute vec4 tangent;","#endif","#if defined( USE_COLOR_ALPHA )","\tattribute vec4 color;","#elif defined( USE_COLOR )","\tattribute vec3 color;","#endif","#ifdef USE_SKINNING","\tattribute vec4 skinIndex;","\tattribute vec4 skinWeight;","#endif",`
`].filter(zr).join(`
`),p=[Rd(n),"#define SHADER_TYPE "+n.shaderType,"#define SHADER_NAME "+n.shaderName,f,n.useFog&&n.fog?"#define USE_FOG":"",n.useFog&&n.fogExp2?"#define FOG_EXP2":"",n.alphaToCoverage?"#define ALPHA_TO_COVERAGE":"",n.map?"#define USE_MAP":"",n.matcap?"#define USE_MATCAP":"",n.envMap?"#define USE_ENVMAP":"",n.envMap?"#define "+c:"",n.envMap?"#define "+u:"",n.envMap?"#define "+d:"",n.envMapPMREM?"#define ENVMAP_MAX_LOD "+n.envMapMaxLod+".0":"",n.envMapPMREM?"#define ENVMAP_SIZE "+n.envMapSize+".0":"",n.lightMap?"#define USE_LIGHTMAP":"",n.aoMap?"#define USE_AOMAP":"",n.bumpMap?"#define USE_BUMPMAP":"",n.normalMap?"#define USE_NORMALMAP":"",n.normalMapObjectSpace?"#define USE_NORMALMAP_OBJECTSPACE":"",n.normalMapTangentSpace?"#define USE_NORMALMAP_TANGENTSPACE":"",n.packedNormalMap?"#define USE_PACKED_NORMALMAP":"",n.emissiveMap?"#define USE_EMISSIVEMAP":"",n.anisotropy?"#define USE_ANISOTROPY":"",n.anisotropyMap?"#define USE_ANISOTROPYMAP":"",n.clearcoat?"#define USE_CLEARCOAT":"",n.clearcoatMap?"#define USE_CLEARCOATMAP":"",n.clearcoatRoughnessMap?"#define USE_CLEARCOAT_ROUGHNESSMAP":"",n.clearcoatNormalMap?"#define USE_CLEARCOAT_NORMALMAP":"",n.diffuseRoughness?"#define USE_DIFFUSE_ROUGHNESS":"",n.diffuseRoughnessMap?"#define USE_DIFFUSE_ROUGHNESSMAP":"",n.dispersion?"#define USE_DISPERSION":"",n.retroreflection?"#define USE_RETROREFLECTION":"",n.iridescence?"#define USE_IRIDESCENCE":"",n.iridescenceMap?"#define USE_IRIDESCENCEMAP":"",n.iridescenceThicknessMap?"#define USE_IRIDESCENCE_THICKNESSMAP":"",n.specularMap?"#define USE_SPECULARMAP":"",n.specularColorMap?"#define USE_SPECULAR_COLORMAP":"",n.specularIntensityMap?"#define USE_SPECULAR_INTENSITYMAP":"",n.roughnessMap?"#define USE_ROUGHNESSMAP":"",n.metalnessMap?"#define USE_METALNESSMAP":"",n.alphaMap?"#define USE_ALPHAMAP":"",n.alphaTest?"#define USE_ALPHATEST":"",n.alphaHash?"#define USE_ALPHAHASH":"",n.sheen?"#define USE_SHEEN":"",n.sheenColorMap?"#define USE_SHEEN_COLORMAP":"",n.sheenRoughnessMap?"#define USE_SHEEN_ROUGHNESSMAP":"",n.transmission?"#define USE_TRANSMISSION":"",n.transmissionMap?"#define USE_TRANSMISSIONMAP":"",n.thicknessMap?"#define USE_THICKNESSMAP":"",n.vertexTangents&&n.flatShading===!1?"#define USE_TANGENT":"",n.vertexColors||n.instancingColor?"#define USE_COLOR":"",n.vertexAlphas||n.batchingColor?"#define USE_COLOR_ALPHA":"",n.vertexUv1s?"#define USE_UV1":"",n.vertexUv2s?"#define USE_UV2":"",n.vertexUv3s?"#define USE_UV3":"",n.pointsUvs?"#define USE_POINTS_UV":"",n.gradientMap?"#define USE_GRADIENTMAP":"",n.flatShading?"#define FLAT_SHADED":"",n.doubleSided?"#define DOUBLE_SIDED":"",n.flipSided?"#define FLIP_SIDED":"",n.shadowMapEnabled?"#define USE_SHADOWMAP":"",n.shadowMapEnabled?"#define "+l:"",n.premultipliedAlpha?"#define PREMULTIPLIED_ALPHA":"",n.numLightProbes>0?"#define USE_LIGHT_PROBES":"",n.decodeVideoTexture?"#define DECODE_VIDEO_TEXTURE":"",n.decodeVideoTextureEmissive?"#define DECODE_VIDEO_TEXTURE_EMISSIVE":"",n.logarithmicDepthBuffer?"#define USE_LOGARITHMIC_DEPTH_BUFFER":"",n.reversedDepthBuffer?"#define USE_REVERSED_DEPTH_BUFFER":"","uniform mat4 viewMatrix;","uniform vec3 cameraPosition;","uniform bool isOrthographic;",n.toneMapping!==mi?"#define TONE_MAPPING":"",n.toneMapping!==mi?ue.tonemapping_pars_fragment:"",n.toneMapping!==mi?ax("toneMapping",n.toneMapping):"",n.dithering?"#define DITHERING":"",n.opaque?"#define OPAQUE":"",ue.colorspace_pars_fragment,sx("linearToOutputTexel",n.outputColorSpace),ox(),n.useDepthPacking?"#define DEPTH_PACKING "+n.depthPacking:"",`
`].filter(zr).join(`
`);if(a=Hc(a),a=Td(a,n),a=wd(a,n),o=Hc(o),o=Td(o,n),o=wd(o,n),a=Ad(a),o=Ad(o),n.isRawShaderMaterial!==!0)m=`#version 300 es
`,S=[h,"#define attribute in","#define varying out","#define texture2D texture"].join(`
`)+`
`+S,p=["#define varying in",n.glslVersion===ac?"":"layout(location = 0) out highp vec4 pc_fragColor;",n.glslVersion===ac?"":"#define gl_FragColor pc_fragColor","#define gl_FragDepthEXT gl_FragDepth","#define texture2D texture","#define textureCube texture","#define texture2DProj textureProj","#define texture2DLodEXT textureLod","#define texture2DProjLodEXT textureProjLod","#define textureCubeLodEXT textureLod","#define texture2DGradEXT textureGrad","#define texture2DProjGradEXT textureProjGrad","#define textureCubeGradEXT textureGrad"].join(`
`)+`
`+p;let T=m+S+a,w=m+p+o,b=Sd(s,s.VERTEX_SHADER,T),C=Sd(s,s.FRAGMENT_SHADER,w);if(s.attachShader(g,b),s.attachShader(g,C),n.index0AttributeName!==void 0)s.bindAttribLocation(g,0,n.index0AttributeName);else if(n.hasPositionAttribute===!0)s.bindAttribLocation(g,0,"position");s.linkProgram(g);function D(V){if(t.debug.checkShaderErrors){let N=s.getProgramInfoLog(g)||"",W=s.getShaderInfoLog(b)||"",rt=s.getShaderInfoLog(C)||"",I=N.trim(),Y=W.trim(),j=rt.trim(),k=!0,J=!0;if(s.getProgramParameter(g,s.LINK_STATUS)===!1)if(k=!1,typeof t.debug.onShaderError==="function")t.debug.onShaderError(s,g,b,C);else{let nt=Ed(s,b,"vertex"),ot=Ed(s,C,"fragment");ee("WebGLProgram: Shader Error "+s.getError()+" - VALIDATE_STATUS "+s.getProgramParameter(g,s.VALIDATE_STATUS)+`

Material Name: `+V.name+`
Material Type: `+V.type+`

Program Info Log: `+I+`
`+nt+`
`+ot)}else if(I!=="")te("WebGLProgram: Program Info Log:",I);else if(Y===""||j==="")J=!1;if(J)V.diagnostics={runnable:k,programLog:I,vertexShader:{log:Y,prefix:S},fragmentShader:{log:j,prefix:p}}}s.deleteShader(b),s.deleteShader(C),_=new kr(s,g),M=hx(s,g)}let _;this.getUniforms=function(){if(_===void 0)D(this);return _};let M;this.getAttributes=function(){if(M===void 0)D(this);return M};let P=n.rendererExtensionParallelShaderCompile===!1;return this.isReady=function(){if(P===!1)P=s.getProgramParameter(g,tx);return P},this.destroy=function(){i.releaseStatesOfProgram(this),s.deleteProgram(g),this.program=void 0},this.type=n.shaderType,this.name=n.shaderName,this.id=ex++,this.cacheKey=e,this.usedTimes=1,this.program=g,this.vertexShader=b,this.fragmentShader=C,this}var Sx=0;class qd{constructor(){this.shaderCache=new Map,this.materialCache=new Map}update(t,e,n){let i=this._getShaderCacheForMaterial(t);if(i.has(e)===!1)i.add(e),e.usedTimes++;if(i.has(n)===!1)i.add(n),n.usedTimes++;return this}remove(t){let e=this.materialCache.get(t);for(let n of e)if(n.usedTimes--,n.usedTimes===0)this.shaderCache.delete(n.code);return this.materialCache.delete(t),this}getVertexShaderStage(t){return this._getShaderStage(t.vertexShader)}getFragmentShaderStage(t){return this._getShaderStage(t.fragmentShader)}dispose(){this.shaderCache.clear(),this.materialCache.clear()}_getShaderCacheForMaterial(t){let e=this.materialCache,n=e.get(t);if(n===void 0)n=new Set,e.set(t,n);return n}_getShaderStage(t){let e=this.shaderCache,n=e.get(t);if(n===void 0)n=new Yd(t),e.set(t,n);return n}}class Yd{constructor(t){this.id=Sx++,this.code=t,this.usedTimes=0}}function bx(t){return t===as||t===Ba||t===za}function Ex(t,e,n,i,s,r){let a=new wr,o=new qd,l=new Set,c=[],u=new Map,d=i.logarithmicDepthBuffer,h={MeshDepthMaterial:"depth",MeshDistanceMaterial:"distance",MeshNormalMaterial:"normal",MeshBasicMaterial:"basic",MeshLambertMaterial:"lambert",MeshPhongMaterial:"phong",MeshToonMaterial:"toon",MeshStandardMaterial:"physical",MeshPhysicalMaterial:"physical",MeshMatcapMaterial:"matcap",LineBasicMaterial:"basic",LineDashedMaterial:"dashed",PointsMaterial:"points",ShadowMaterial:"shadow",SpriteMaterial:"sprite"};function f(_){if(l.add(_),_===0)return"uv";return`uv${_}`}function g(_,M,P,V,N,W){let rt=V.fog,I=N.geometry,Y=_.isMeshStandardMaterial||_.isMeshLambertMaterial||_.isMeshPhongMaterial?V.environment:null,j=_.isMeshStandardMaterial||_.isMeshLambertMaterial&&!_.envMap||_.isMeshPhongMaterial&&!_.envMap,k=e.get(_.envMap||Y,j),J=h[_.type],nt=i.precision;if(_.precision!==null){if(nt=i.getMaxPrecision(_.precision),nt!==_.precision)te("WebGLProgram.getParameters:",_.precision,"not supported, using",nt,"instead.")}let ot=I.morphAttributes.position||I.morphAttributes.normal||I.morphAttributes.color,pt=ot!==void 0?ot.length:0,Ft=0;if(I.morphAttributes.position!==void 0)Ft=1;if(I.morphAttributes.normal!==void 0)Ft=2;if(I.morphAttributes.color!==void 0)Ft=3;let ct,mt,Bt,$t;if(J){let Rt=_i[J];ct=Rt.vertexShader,mt=Rt.fragmentShader}else{ct=_.vertexShader,mt=_.fragmentShader;let Rt=o.getVertexShaderStage(_),Ee=o.getFragmentShaderStage(_);o.update(_,Rt,Ee),Bt=Rt.id,$t=Ee.id}let Yt=t.getRenderTarget(),Ut=t.state.buffers.depth.getReversed(),xe=N.isInstancedMesh===!0,le=N.isBatchedMesh===!0,Kt=!!_.map,de=!!_.matcap,dt=!!k,vt=dt&&k.isPMREMTexture===!0,St=!!_.aoMap,Nt=!!_.lightMap,gt=!!_.bumpMap&&_.wireframe===!1,Vt=!!_.normalMap,Ot=!!_.displacementMap,Qt=!!_.emissiveMap,he=!!_.metalnessMap,Ae=!!_.roughnessMap,O=_.anisotropy>0,$e=_.clearcoat>0,se=_.diffuseRoughness>0,He=_.dispersion>0,At=_.retroreflectivity>0,Ce=_.iridescence>0,Jt=_.sheen>0,ne=_.transmission>0,Ve=O&&!!_.anisotropyMap,E=$e&&!!_.clearcoatMap,x=$e&&!!_.clearcoatNormalMap,q=$e&&!!_.clearcoatRoughnessMap,K=se&&!!_.diffuseRoughnessMap,ht=Ce&&!!_.iridescenceMap,ft=Ce&&!!_.iridescenceThicknessMap,it=Jt&&!!_.sheenColorMap,tt=Jt&&!!_.sheenRoughnessMap,at=!!_.specularMap,yt=!!_.specularColorMap,L=!!_.specularIntensityMap,lt=ne&&!!_.transmissionMap,st=ne&&!!_.thicknessMap,_t=!!_.gradientMap,Mt=!!_.alphaMap,Et=_.alphaTest>0,Wt=!!_.alphaHash,kt=!!_.extensions,It=mi;if(_.toneMapped){if(Yt===null||Yt.isXRRenderTarget===!0)It=t.toneMapping}let qt=vt?k.isCompressedCubeTexture?k.image[0].mipmaps:k.mipmaps:null,ce={shaderID:J,shaderType:_.type,shaderName:_.name,vertexShader:ct,fragmentShader:mt,defines:_.defines,customVertexShaderID:Bt,customFragmentShaderID:$t,isRawShaderMaterial:_.isRawShaderMaterial===!0,glslVersion:_.glslVersion,precision:nt,batching:le,batchingColor:le&&N._colorsTexture!==null,instancing:xe,instancingColor:xe&&N.instanceColor!==null,instancingMorph:xe&&N.morphTexture!==null,outputColorSpace:Yt===null?t.outputColorSpace:Yt.isXRRenderTarget===!0?Yt.texture.colorSpace:Se.workingColorSpace,alphaToCoverage:!!_.alphaToCoverage,map:Kt,matcap:de,envMap:dt,envMapMode:dt&&k.mapping,envMapPMREM:vt,envMapMaxLod:vt?qt.length-1:null,envMapSize:vt?qt[0].width:null,aoMap:St,lightMap:Nt,bumpMap:gt,normalMap:Vt,displacementMap:Ot,emissiveMap:Qt,normalMapObjectSpace:Vt&&_.normalMapType===Vu,normalMapTangentSpace:Vt&&_.normalMapType===tc,packedNormalMap:Vt&&_.normalMapType===tc&&bx(_.normalMap.format),metalnessMap:he,roughnessMap:Ae,anisotropy:O,anisotropyMap:Ve,clearcoat:$e,clearcoatMap:E,clearcoatNormalMap:x,clearcoatRoughnessMap:q,diffuseRoughness:se,diffuseRoughnessMap:K,dispersion:He,retroreflection:At,iridescence:Ce,iridescenceMap:ht,iridescenceThicknessMap:ft,sheen:Jt,sheenColorMap:it,sheenRoughnessMap:tt,specularMap:at,specularColorMap:yt,specularIntensityMap:L,transmission:ne,transmissionMap:lt,thicknessMap:st,gradientMap:_t,opaque:_.transparent===!1&&_.blending===yr&&_.alphaToCoverage===!1,alphaMap:Mt,alphaTest:Et,alphaHash:Wt,combine:_.combine,mapUv:Kt&&f(_.map.channel),aoMapUv:St&&f(_.aoMap.channel),lightMapUv:Nt&&f(_.lightMap.channel),bumpMapUv:gt&&f(_.bumpMap.channel),normalMapUv:Vt&&f(_.normalMap.channel),displacementMapUv:Ot&&f(_.displacementMap.channel),emissiveMapUv:Qt&&f(_.emissiveMap.channel),metalnessMapUv:he&&f(_.metalnessMap.channel),roughnessMapUv:Ae&&f(_.roughnessMap.channel),anisotropyMapUv:Ve&&f(_.anisotropyMap.channel),clearcoatMapUv:E&&f(_.clearcoatMap.channel),clearcoatNormalMapUv:x&&f(_.clearcoatNormalMap.channel),clearcoatRoughnessMapUv:q&&f(_.clearcoatRoughnessMap.channel),diffuseRoughnessMapUv:K&&f(_.diffuseRoughnessMap.channel),iridescenceMapUv:ht&&f(_.iridescenceMap.channel),iridescenceThicknessMapUv:ft&&f(_.iridescenceThicknessMap.channel),sheenColorMapUv:it&&f(_.sheenColorMap.channel),sheenRoughnessMapUv:tt&&f(_.sheenRoughnessMap.channel),specularMapUv:at&&f(_.specularMap.channel),specularColorMapUv:yt&&f(_.specularColorMap.channel),specularIntensityMapUv:L&&f(_.specularIntensityMap.channel),transmissionMapUv:lt&&f(_.transmissionMap.channel),thicknessMapUv:st&&f(_.thicknessMap.channel),alphaMapUv:Mt&&f(_.alphaMap.channel),vertexTangents:!!I.attributes.tangent&&(Vt||O),vertexNormals:!!I.attributes.normal,vertexColors:_.vertexColors,vertexAlphas:_.vertexColors===!0&&!!I.attributes.color&&I.attributes.color.itemSize===4,pointsUvs:N.isPoints===!0&&!!I.attributes.uv&&(Kt||Mt),fog:!!rt,useFog:_.fog===!0,fogExp2:!!rt&&rt.isFogExp2,flatShading:_.wireframe===!1&&(_.flatShading===!0||I.attributes.normal===void 0&&Vt===!1&&(_.isMeshLambertMaterial||_.isMeshPhongMaterial||_.isMeshStandardMaterial||_.isMeshPhysicalMaterial)),sizeAttenuation:_.sizeAttenuation===!0,logarithmicDepthBuffer:d,reversedDepthBuffer:Ut,skinning:N.isSkinnedMesh===!0,hasPositionAttribute:I.attributes.position!==void 0,morphTargets:I.morphAttributes.position!==void 0,morphNormals:I.morphAttributes.normal!==void 0,morphColors:I.morphAttributes.color!==void 0,morphTargetsCount:pt,morphTextureStride:Ft,numSunLights:M.sun.length,numDirLights:M.directional.length,numPointLights:M.point.length,numSpotLights:M.spot.length,numSpotLightMaps:M.spotLightMap.length,numRectAreaLights:M.rectArea.length,numHemiLights:M.hemi.length,numSunLightShadows:M.sunShadowMap.length,numDirLightShadows:M.directionalShadowMap.length,numPointLightShadows:M.pointShadowMap.length,numSpotLightShadows:M.spotShadowMap.length,numSpotLightShadowsWithMaps:M.numSpotLightShadowsWithMaps,numLightProbes:M.numLightProbes,numLightProbeGrids:W.filter((Rt)=>Rt.texture!==null).length,numClippingPlanes:r.numPlanes,numClipIntersection:r.numIntersection,dithering:_.dithering,shadowMapEnabled:t.shadowMap.enabled&&P.length>0,shadowMapType:t.shadowMap.type,toneMapping:It,decodeVideoTexture:Kt&&_.map.isVideoTexture===!0&&Se.getTransfer(_.map.colorSpace)===Fe,decodeVideoTextureEmissive:Qt&&_.emissiveMap.isVideoTexture===!0&&Se.getTransfer(_.emissiveMap.colorSpace)===Fe,premultipliedAlpha:_.premultipliedAlpha,doubleSided:_.side===Xn,flipSided:_.side===xn,useDepthPacking:_.depthPacking>=0,depthPacking:_.depthPacking||0,index0AttributeName:_.index0AttributeName,extensionClipCullDistance:kt&&_.extensions.clipCullDistance===!0&&n.has("WEBGL_clip_cull_distance"),extensionMultiDraw:(kt&&_.extensions.multiDraw===!0||le)&&n.has("WEBGL_multi_draw"),rendererExtensionParallelShaderCompile:n.has("KHR_parallel_shader_compile"),customProgramCacheKey:_.customProgramCacheKey()};return ce.vertexUv1s=l.has(1),ce.vertexUv2s=l.has(2),ce.vertexUv3s=l.has(3),l.clear(),ce}function S(_){let M=[];if(_.shaderID)M.push(_.shaderID);else M.push(_.customVertexShaderID),M.push(_.customFragmentShaderID);if(_.defines!==void 0)for(let P in _.defines)M.push(P),M.push(_.defines[P]);if(_.isRawShaderMaterial===!1)p(M,_),m(M,_),M.push(t.outputColorSpace);return M.push(_.customProgramCacheKey),M.join()}function p(_,M){_.push(M.precision),_.push(M.outputColorSpace),_.push(M.envMapMode),_.push(M.envMapPMREM),_.push(M.envMapMaxLod),_.push(M.envMapSize),_.push(M.mapUv),_.push(M.alphaMapUv),_.push(M.lightMapUv),_.push(M.aoMapUv),_.push(M.bumpMapUv),_.push(M.normalMapUv),_.push(M.displacementMapUv),_.push(M.emissiveMapUv),_.push(M.metalnessMapUv),_.push(M.roughnessMapUv),_.push(M.anisotropyMapUv),_.push(M.clearcoatMapUv),_.push(M.clearcoatNormalMapUv),_.push(M.clearcoatRoughnessMapUv),_.push(M.diffuseRoughnessMapUv),_.push(M.iridescenceMapUv),_.push(M.iridescenceThicknessMapUv),_.push(M.sheenColorMapUv),_.push(M.sheenRoughnessMapUv),_.push(M.specularMapUv),_.push(M.specularColorMapUv),_.push(M.specularIntensityMapUv),_.push(M.transmissionMapUv),_.push(M.thicknessMapUv),_.push(M.combine),_.push(M.fogExp2),_.push(M.sizeAttenuation),_.push(M.morphTargetsCount),_.push(M.numSunLights),_.push(M.numDirLights),_.push(M.numPointLights),_.push(M.numSpotLights),_.push(M.numSpotLightMaps),_.push(M.numHemiLights),_.push(M.numRectAreaLights),_.push(M.numSunLightShadows),_.push(M.numDirLightShadows),_.push(M.numPointLightShadows),_.push(M.numSpotLightShadows),_.push(M.numSpotLightShadowsWithMaps),_.push(M.numLightProbes),_.push(M.numLightProbeGrids),_.push(M.shadowMapType),_.push(M.toneMapping),_.push(M.numClippingPlanes),_.push(M.numClipIntersection),_.push(M.depthPacking)}function m(_,M){if(a.disableAll(),M.instancing)a.enable(0);if(M.instancingColor)a.enable(1);if(M.instancingMorph)a.enable(2);if(M.matcap)a.enable(3);if(M.envMap)a.enable(4);if(M.normalMapObjectSpace)a.enable(5);if(M.normalMapTangentSpace)a.enable(6);if(M.clearcoat)a.enable(7);if(M.iridescence)a.enable(8);if(M.alphaTest)a.enable(9);if(M.vertexColors)a.enable(10);if(M.vertexAlphas)a.enable(11);if(M.vertexUv1s)a.enable(12);if(M.vertexUv2s)a.enable(13);if(M.vertexUv3s)a.enable(14);if(M.vertexTangents)a.enable(15);if(M.anisotropy)a.enable(16);if(M.alphaHash)a.enable(17);if(M.batching)a.enable(18);if(M.dispersion)a.enable(19);if(M.retroreflection)a.enable(24);if(M.diffuseRoughness)a.enable(25);if(M.batchingColor)a.enable(20);if(M.gradientMap)a.enable(21);if(M.packedNormalMap)a.enable(22);if(M.vertexNormals)a.enable(23);if(_.push(a.mask),a.disableAll(),M.fog)a.enable(0);if(M.useFog)a.enable(1);if(M.flatShading)a.enable(2);if(M.logarithmicDepthBuffer)a.enable(3);if(M.reversedDepthBuffer)a.enable(4);if(M.skinning)a.enable(5);if(M.morphTargets)a.enable(6);if(M.morphNormals)a.enable(7);if(M.morphColors)a.enable(8);if(M.premultipliedAlpha)a.enable(9);if(M.shadowMapEnabled)a.enable(10);if(M.doubleSided)a.enable(11);if(M.flipSided)a.enable(12);if(M.useDepthPacking)a.enable(13);if(M.dithering)a.enable(14);if(M.transmission)a.enable(15);if(M.sheen)a.enable(16);if(M.opaque)a.enable(17);if(M.pointsUvs)a.enable(18);if(M.decodeVideoTexture)a.enable(19);if(M.decodeVideoTextureEmissive)a.enable(20);if(M.alphaToCoverage)a.enable(21);if(M.numLightProbeGrids>0)a.enable(22);if(M.hasPositionAttribute)a.enable(23);_.push(a.mask)}function T(_){let M=h[_.type],P;if(M){let V=_i[M];P=ad.clone(V.uniforms)}else P=_.uniforms;return P}function w(_,M){let P=u.get(M);if(P!==void 0)++P.usedTimes;else P=new Mx(t,M,_,s),c.push(P),u.set(M,P);return P}function b(_){if(--_.usedTimes===0){let M=c.indexOf(_);c[M]=c[c.length-1],c.pop(),u.delete(_.cacheKey),_.destroy()}}function C(_){o.remove(_)}function D(){o.dispose()}return{getParameters:g,getProgramCacheKey:S,getUniforms:T,acquireProgram:w,releaseProgram:b,releaseShaderCache:C,programs:c,dispose:D}}function Tx(){let t=new WeakMap;function e(a){return t.has(a)}function n(a){let o=t.get(a);if(o===void 0)o={},t.set(a,o);return o}function i(a){t.delete(a)}function s(a,o,l){t.get(a)[o]=l}function r(){t=new WeakMap}return{has:e,get:n,remove:i,update:s,dispose:r}}function wx(t,e){if(t.groupOrder!==e.groupOrder)return t.groupOrder-e.groupOrder;else if(t.renderOrder!==e.renderOrder)return t.renderOrder-e.renderOrder;else if(t.material.id!==e.material.id)return t.material.id-e.material.id;else if(t.materialVariant!==e.materialVariant)return t.materialVariant-e.materialVariant;else if(t.z!==e.z)return t.z-e.z;else return t.id-e.id}function Cd(t,e){if(t.groupOrder!==e.groupOrder)return t.groupOrder-e.groupOrder;else if(t.renderOrder!==e.renderOrder)return t.renderOrder-e.renderOrder;else if(t.z!==e.z)return e.z-t.z;else return t.id-e.id}function Id(){let t=[],e=0,n=[],i=[],s=[];function r(){e=0,n.length=0,i.length=0,s.length=0}function a(h){let f=0;if(h.isInstancedMesh)f+=2;if(h.isSkinnedMesh)f+=1;return f}function o(h,f,g,S,p,m){let T=t[e];if(T===void 0)T={id:h.id,object:h,geometry:f,material:g,materialVariant:a(h),groupOrder:S,renderOrder:h.renderOrder,z:p,group:m},t[e]=T;else T.id=h.id,T.object=h,T.geometry=f,T.material=g,T.materialVariant=a(h),T.groupOrder=S,T.renderOrder=h.renderOrder,T.z=p,T.group=m;return e++,T}function l(h,f,g,S,p,m,T){if(T.reversedDepth===!0)p=-p;let w=o(h,f,g,S,p,m);if(g.transmission>0)i.push(w);else if(g.transparent===!0)s.push(w);else n.push(w)}function c(h,f,g,S,p,m){let T=o(h,f,g,S,p,m);if(g.transmission>0)i.unshift(T);else if(g.transparent===!0)s.unshift(T);else n.unshift(T)}function u(h,f){if(n.length>1)n.sort(h||wx);if(i.length>1)i.sort(f||Cd);if(s.length>1)s.sort(f||Cd)}function d(){for(let h=e,f=t.length;h<f;h++){let g=t[h];if(g.id===null)break;g.id=null,g.object=null,g.geometry=null,g.material=null,g.group=null}}return{opaque:n,transmissive:i,transparent:s,init:r,push:l,unshift:c,finish:d,sort:u}}function Ax(){let t=new WeakMap;function e(i,s){let r=t.get(i),a;if(r===void 0)a=new Id,t.set(i,[a]);else if(s>=r.length)a=new Id,r.push(a);else a=r[s];return a}function n(){t=new WeakMap}return{get:e,dispose:n}}function Rx(){let t={};return{get:function(e){if(t[e.id]!==void 0)return t[e.id];let n;switch(e.type){case"SunLight":case"DirectionalLight":n={direction:new B,color:new ae};break;case"SpotLight":n={position:new B,direction:new B,color:new ae,distance:0,coneCos:0,penumbraCos:0,decay:0};break;case"PointLight":n={position:new B,color:new ae,distance:0,decay:0};break;case"HemisphereLight":n={direction:new B,skyColor:new ae,groundColor:new ae};break;case"RectAreaLight":n={color:new ae,position:new B,halfWidth:new B,halfHeight:new B};break}return t[e.id]=n,n}}}function Cx(){let t={};return{get:function(e){if(t[e.id]!==void 0)return t[e.id];let n;switch(e.type){case"SunLight":case"DirectionalLight":n={shadowIntensity:1,shadowBias:0,shadowNormalBias:0,shadowRadius:1,shadowMapSize:new bt};break;case"SpotLight":n={shadowIntensity:1,shadowBias:0,shadowNormalBias:0,shadowRadius:1,shadowMapSize:new bt};break;case"PointLight":n={shadowIntensity:1,shadowBias:0,shadowNormalBias:0,shadowRadius:1,shadowMapSize:new bt,shadowCameraNear:1,shadowCameraFar:1e3};break}return t[e.id]=n,n}}}var Ix=0;function Px(t,e){return(e.castShadow?2:0)-(t.castShadow?2:0)+(e.map?1:0)-(t.map?1:0)}function Lx(t){let e=new Rx,n=Cx(),i={version:0,hash:{sunLength:-1,directionalLength:-1,pointLength:-1,spotLength:-1,rectAreaLength:-1,hemiLength:-1,numSunShadows:-1,numDirectionalShadows:-1,numPointShadows:-1,numSpotShadows:-1,numSpotMaps:-1,numLightProbes:-1},ambient:[0,0,0],probe:[],sun:[],sunShadow:[],sunShadowMap:[],sunShadowMatrix:[],sunShadowCascade:[],directional:[],directionalShadow:[],directionalShadowMap:[],directionalShadowMatrix:[],spot:[],spotLightMap:[],spotShadow:[],spotShadowMap:[],spotLightMatrix:[],rectArea:[],rectAreaLTC1:null,rectAreaLTC2:null,point:[],pointShadow:[],pointShadowMap:[],pointShadowMatrix:[],hemi:[],numSpotLightShadowsWithMaps:0,numLightProbes:0};for(let c=0;c<9;c++)i.probe.push(new B);let s=new B,r=new Re,a=new Re;function o(c){let u=0,d=0,h=0;for(let W=0;W<9;W++)i.probe[W].set(0,0,0);let f=0,g=0,S=0,p=0,m=0,T=0,w=0,b=0,C=0,D=0,_=0,M=0,P=0,V=0;c.sort(Px);for(let W=0,rt=c.length;W<rt;W++){let I=c[W],{color:Y,intensity:j,distance:k}=I,J=null;if(I.shadow&&I.shadow.map)if(I.shadow.map.texture.format===as)J=I.shadow.map.texture;else J=I.shadow.map.depthTexture||I.shadow.map.texture;if(I.isAmbientLight)u+=Y.r*j,d+=Y.g*j,h+=Y.b*j;else if(I.isLightProbe){for(let nt=0;nt<9;nt++)i.probe[nt].addScaledVector(I.sh.coefficients[nt],j);V++}else if(I.isSunLight){let nt=e.get(I);if(nt.color.copy(I.color).multiplyScalar(I.intensity),I.castShadow){let ot=I.shadow,pt=n.get(I);pt.shadowIntensity=ot.intensity,pt.shadowBias=ot.bias,pt.shadowNormalBias=ot.normalBias,pt.shadowRadius=ot.radius,pt.shadowMapSize.copy(ot.mapSize).multiply(ot.getFrameExtents()),i.sunShadow[g]=pt,i.sunShadowMap[g]=J;let Ft=ot.getViewportCount();for(let ct=0;ct<Ft;ct++)i.sunShadowMatrix[S+ct]=ot.getMatrix(ct),i.sunShadowCascade[S+ct]=ot._cascadeData[ct];S+=Ft,g++}i.sun[f]=nt,f++}else if(I.isDirectionalLight){let nt=e.get(I);if(nt.color.copy(I.color).multiplyScalar(I.intensity),I.castShadow){let ot=I.shadow,pt=n.get(I);pt.shadowIntensity=ot.intensity,pt.shadowBias=ot.bias,pt.shadowNormalBias=ot.normalBias,pt.shadowRadius=ot.radius,pt.shadowMapSize=ot.mapSize,i.directionalShadow[p]=pt,i.directionalShadowMap[p]=J,i.directionalShadowMatrix[p]=I.shadow.matrix,C++}i.directional[p]=nt,p++}else if(I.isSpotLight){let nt=e.get(I);nt.position.setFromMatrixPosition(I.matrixWorld),nt.color.copy(Y).multiplyScalar(j),nt.distance=k,nt.coneCos=Math.cos(I.angle),nt.penumbraCos=Math.cos(I.angle*(1-I.penumbra)),nt.decay=I.decay,i.spot[T]=nt;let ot=I.shadow;if(I.map){if(i.spotLightMap[M]=I.map,M++,ot.updateMatrices(I),I.castShadow)P++}if(i.spotLightMatrix[T]=ot.matrix,I.castShadow){let pt=n.get(I);pt.shadowIntensity=ot.intensity,pt.shadowBias=ot.bias,pt.shadowNormalBias=ot.normalBias,pt.shadowRadius=ot.radius,pt.shadowMapSize=ot.mapSize,i.spotShadow[T]=pt,i.spotShadowMap[T]=J,_++}T++}else if(I.isRectAreaLight){let nt=e.get(I);nt.color.copy(Y).multiplyScalar(j),nt.halfWidth.set(I.width*.5,0,0),nt.halfHeight.set(0,I.height*.5,0),i.rectArea[w]=nt,w++}else if(I.isPointLight){let nt=e.get(I);if(nt.color.copy(I.color).multiplyScalar(I.intensity),nt.distance=I.distance,nt.decay=I.decay,I.castShadow){let ot=I.shadow,pt=n.get(I);pt.shadowIntensity=ot.intensity,pt.shadowBias=ot.bias,pt.shadowNormalBias=ot.normalBias,pt.shadowRadius=ot.radius,pt.shadowMapSize=ot.mapSize,pt.shadowCameraNear=ot.camera.near,pt.shadowCameraFar=ot.camera.far,i.pointShadow[m]=pt,i.pointShadowMap[m]=J,i.pointShadowMatrix[m]=I.shadow.matrix,D++}i.point[m]=nt,m++}else if(I.isHemisphereLight){let nt=e.get(I);nt.skyColor.copy(I.color).multiplyScalar(j),nt.groundColor.copy(I.groundColor).multiplyScalar(j),i.hemi[b]=nt,b++}}if(w>0)if(t.has("OES_texture_float_linear")===!0)i.rectAreaLTC1=Dt.LTC_FLOAT_1,i.rectAreaLTC2=Dt.LTC_FLOAT_2;else i.rectAreaLTC1=Dt.LTC_HALF_1,i.rectAreaLTC2=Dt.LTC_HALF_2;i.ambient[0]=u,i.ambient[1]=d,i.ambient[2]=h;let N=i.hash;if(N.sunLength!==f||N.directionalLength!==p||N.pointLength!==m||N.spotLength!==T||N.rectAreaLength!==w||N.hemiLength!==b||N.numSunShadows!==g||N.numDirectionalShadows!==C||N.numPointShadows!==D||N.numSpotShadows!==_||N.numSpotMaps!==M||N.numLightProbes!==V)i.sun.length=f,i.directional.length=p,i.spot.length=T,i.rectArea.length=w,i.point.length=m,i.hemi.length=b,i.sunShadow.length=g,i.sunShadowMap.length=g,i.sunShadowMatrix.length=S,i.sunShadowCascade.length=S,i.directionalShadow.length=C,i.directionalShadowMap.length=C,i.directionalShadowMatrix.length=C,i.pointShadow.length=D,i.pointShadowMap.length=D,i.pointShadowMatrix.length=D,i.spotShadow.length=_,i.spotShadowMap.length=_,i.spotLightMatrix.length=_+M-P,i.spotLightMap.length=M,i.numSpotLightShadowsWithMaps=P,i.numLightProbes=V,N.sunLength=f,N.directionalLength=p,N.pointLength=m,N.spotLength=T,N.rectAreaLength=w,N.hemiLength=b,N.numSunShadows=g,N.numDirectionalShadows=C,N.numPointShadows=D,N.numSpotShadows=_,N.numSpotMaps=M,N.numLightProbes=V,i.version=Ix++}function l(c,u){let d=0,h=0,f=0,g=0,S=0,p=0,m=u.matrixWorldInverse;for(let T=0,w=c.length;T<w;T++){let b=c[T];if(b.isSunLight){let C=i.sun[d];C.direction.setFromMatrixPosition(b.matrixWorld),C.direction.transformDirection(m),d++}else if(b.isDirectionalLight){let C=i.directional[h];C.direction.setFromMatrixPosition(b.matrixWorld),s.setFromMatrixPosition(b.target.matrixWorld),C.direction.sub(s),C.direction.transformDirection(m),h++}else if(b.isSpotLight){let C=i.spot[g];C.position.setFromMatrixPosition(b.matrixWorld),C.position.applyMatrix4(m),C.direction.setFromMatrixPosition(b.matrixWorld),s.setFromMatrixPosition(b.target.matrixWorld),C.direction.sub(s),C.direction.transformDirection(m),g++}else if(b.isRectAreaLight){let C=i.rectArea[S];C.position.setFromMatrixPosition(b.matrixWorld),C.position.applyMatrix4(m),a.identity(),r.copy(b.matrixWorld),r.premultiply(m),a.extractRotation(r),C.halfWidth.set(b.width*.5,0,0),C.halfHeight.set(0,b.height*.5,0),C.halfWidth.applyMatrix4(a),C.halfHeight.applyMatrix4(a),S++}else if(b.isPointLight){let C=i.point[f];C.position.setFromMatrixPosition(b.matrixWorld),C.position.applyMatrix4(m),f++}else if(b.isHemisphereLight){let C=i.hemi[p];C.direction.setFromMatrixPosition(b.matrixWorld),C.direction.transformDirection(m),p++}}}return{setup:o,setupView:l,state:i}}function Pd(t){let e=new Lx(t),n=[],i=[],s=[];function r(d){u.camera=d,n.length=0,i.length=0,s.length=0}function a(d){if(d.isLightProbeGrid)s.push(d);else n.push(d)}function o(d){i.push(d)}function l(){e.setup(n),s.sort((d,h)=>d.priority-h.priority||d.id-h.id)}function c(d){e.setupView(n,d)}let u={lightsArray:n,shadowsArray:i,lightProbeGridArray:s,camera:null,lights:e,transmissionRenderTarget:{},textureUnits:0};return{init:r,state:u,setupLights:l,setupLightsView:c,pushLight:a,pushShadow:o}}function Nx(t){let e=new WeakMap;function n(s,r=0){let a=e.get(s),o;if(a===void 0)o=new Pd(t),e.set(s,[o]);else if(r>=a.length)o=new Pd(t),a.push(o);else o=a[r];return o}function i(){e=new WeakMap}return{get:n,dispose:i}}var Dx=`void main() {
	gl_Position = vec4( position, 1.0 );
}`,Ux=`uniform sampler2D shadow_pass;
uniform vec2 resolution;
uniform float radius;
void main() {
	const float samples = float( VSM_SAMPLES );
	float mean = 0.0;
	float squared_mean = 0.0;
	float uvStride = samples <= 1.0 ? 0.0 : 2.0 / ( samples - 1.0 );
	float uvStart = samples <= 1.0 ? 0.0 : - 1.0;
	for ( float i = 0.0; i < samples; i ++ ) {
		float uvOffset = uvStart + i * uvStride;
		#ifdef HORIZONTAL_PASS
			vec2 distribution = texture2D( shadow_pass, ( gl_FragCoord.xy + vec2( uvOffset, 0.0 ) * radius ) / resolution ).rg;
			mean += distribution.x;
			squared_mean += distribution.y * distribution.y + distribution.x * distribution.x;
		#else
			float depth = texture2D( shadow_pass, ( gl_FragCoord.xy + vec2( 0.0, uvOffset ) * radius ) / resolution ).r;
			mean += depth;
			squared_mean += depth * depth;
		#endif
	}
	mean = mean / samples;
	squared_mean = squared_mean / samples;
	float std_dev = sqrt( max( 0.0, squared_mean - mean * mean ) );
	gl_FragColor = vec4( mean, std_dev, 0.0, 1.0 );
}`,Fx=[new B(1,0,0),new B(-1,0,0),new B(0,1,0),new B(0,-1,0),new B(0,0,1),new B(0,0,-1)],Ox=[new B(0,-1,0),new B(0,-1,0),new B(0,0,1),new B(0,0,-1),new B(0,-1,0),new B(0,-1,0)],Ld=new Re,Br=new B,Gc=new B;function Bx(t,e,n){let i=new ns,s=new bt,r=new bt,a=new Ye,o=new Sc,l=new bc,c={},u=n.maxTextureSize,d={[Gs]:xn,[xn]:Gs,[Xn]:Xn},h=new si({defines:{VSM_SAMPLES:8},uniforms:{shadow_pass:{value:null},resolution:{value:new bt},radius:{value:4}},vertexShader:Dx,fragmentShader:Ux}),f=h.clone();f.defines.HORIZONTAL_PASS=1;let g=new pn;g.setAttribute("position",new Sn(new Float32Array([-1,-1,.5,3,-1,.5,-1,3,.5]),3));let S=new Ze(g,h),p=this;this.enabled=!1,this.autoUpdate=!0,this.needsUpdate=!1,this.type=vr;let m=this.type;this.render=function(D,_,M){if(p.enabled===!1)return;if(p.autoUpdate===!1&&p.needsUpdate===!1)return;if(D.length===0)return;if(this.type===ru)te("WebGLShadowMap: PCFSoftShadowMap has been removed. Using PCFShadowMap instead."),this.type=vr;let P=t.getRenderTarget(),V=t.getActiveCubeFace(),N=t.getActiveMipmapLevel(),W=t.state;if(W.setBlending(ss),W.buffers.depth.getReversed()===!0)W.buffers.color.setClear(0,0,0,0);else W.buffers.color.setClear(1,1,1,1);W.buffers.depth.setTest(!0),W.setScissorTest(!1);let rt=m!==this.type;if(rt)_.traverse(function(I){if(I.material)if(Array.isArray(I.material))I.material.forEach((Y)=>Y.needsUpdate=!0);else I.material.needsUpdate=!0});for(let I=0,Y=D.length;I<Y;I++){let j=D[I],k=j.shadow;if(k===void 0){te("WebGLShadowMap:",j,"has no shadow.");continue}if(k.autoUpdate===!1&&k.needsUpdate===!1)continue;s.copy(k.mapSize);let J=k.getFrameExtents();if(s.multiply(J),r.copy(k.mapSize),s.x>u||s.y>u){if(s.x>u)r.x=Math.floor(u/J.x),s.x=r.x*J.x,k.mapSize.x=r.x;if(s.y>u)r.y=Math.floor(u/J.y),s.y=r.y*J.y,k.mapSize.y=r.y}let nt=t.state.buffers.depth.getReversed();if(k.camera._reversedDepth=nt,k.map===null||rt===!0){if(k.map!==null){if(k.map.depthTexture!==null)k.map.depthTexture.dispose(),k.map.depthTexture=null;k.map.dispose()}if(this.type===ks){if(j.isPointLight){te("WebGLShadowMap: VSM shadow maps are not supported for PointLights. Use PCF or BasicShadowMap instead.");continue}k.map=new Rn(s.x,s.y,{format:as,type:qn,minFilter:bn,magFilter:bn,generateMipmaps:!1}),k.map.texture.name=j.name+".shadowMap",k.map.depthTexture=new Xi(s.x,s.y,Ai),k.map.depthTexture.name=j.name+".shadowMapDepth",k.map.depthTexture.format=Xs,k.map.depthTexture.compareFunction=null,k.map.depthTexture.minFilter=ki,k.map.depthTexture.magFilter=ki}else{if(j.isPointLight)k.map=new oo(s.x),k.map.depthTexture=new Ya(s.x,Hi);else k.map=new Rn(s.x,s.y),k.map.depthTexture=new Xi(s.x,s.y,Hi);if(k.map.depthTexture.name=j.name+".shadowMap",k.map.depthTexture.format=Xs,this.type===vr)k.map.depthTexture.compareFunction=nt?sc:ic,k.map.depthTexture.minFilter=bn,k.map.depthTexture.magFilter=bn;else k.map.depthTexture.compareFunction=null,k.map.depthTexture.minFilter=ki,k.map.depthTexture.magFilter=ki}k.camera.updateProjectionMatrix()}if(k.map.isWebGLCubeRenderTarget!==!0&&(k.map.width!==s.x||k.map.height!==s.y))k.map.setSize(s.x,s.y);let ot=k.map.isWebGLCubeRenderTarget?6:k.getViewportCount();if(j.isPointLight!==!0)k.updateMatrices(j,M);let pt=(k.camera.layers.mask&4294967294)!==0?k.camera.layers:M.layers;for(let Ft=0;Ft<ot;Ft++){let ct=k.getCamera(Ft);if(j.isPointLight){let{camera:mt,matrix:Bt}=k,$t=j.distance||mt.far;if($t!==mt.far)mt.far=$t,mt.updateProjectionMatrix();Br.setFromMatrixPosition(j.matrixWorld),mt.position.copy(Br),Gc.copy(mt.position),Gc.add(Fx[Ft]),mt.up.copy(Ox[Ft]),mt.lookAt(Gc),mt.updateMatrixWorld(),Bt.makeTranslation(-Br.x,-Br.y,-Br.z),Ld.multiplyMatrices(mt.projectionMatrix,mt.matrixWorldInverse),k._frustum.setFromProjectionMatrix(Ld,mt.coordinateSystem,mt.reversedDepth)}if(k.map.isWebGLCubeRenderTarget)t.setRenderTarget(k.map,Ft),t.clear();else{if(Ft===0)t.setRenderTarget(k.map),t.clear();let mt=k.getViewport(Ft);a.set(r.x*mt.x,r.y*mt.y,r.x*mt.z,r.y*mt.w),W.viewport(a)}i=k.getFrustum(Ft),b(_,M,ct,j,pt,this.type)}if(k.isPointLightShadow!==!0&&this.type===ks)T(k,M);k.needsUpdate=!1}m=this.type,p.needsUpdate=!1,t.setRenderTarget(P,V,N)};function T(D,_){let M=e.update(S);if(h.defines.VSM_SAMPLES!==D.blurSamples)h.defines.VSM_SAMPLES=D.blurSamples,f.defines.VSM_SAMPLES=D.blurSamples,h.needsUpdate=!0,f.needsUpdate=!0;if(D.mapPass===null)D.mapPass=new Rn(s.x,s.y,{format:as,type:qn});else if(D.mapPass.width!==D.map.width||D.mapPass.height!==D.map.height)D.mapPass.setSize(D.map.width,D.map.height);h.uniforms.shadow_pass.value=D.map.depthTexture,h.uniforms.resolution.value.set(D.map.width,D.map.height),h.uniforms.radius.value=D.radius,t.setRenderTarget(D.mapPass),t.clear(),t.renderBufferDirect(_,null,M,h,S,null),f.uniforms.shadow_pass.value=D.mapPass.texture,f.uniforms.resolution.value.set(D.map.width,D.map.height),f.uniforms.radius.value=D.radius,t.setRenderTarget(D.map),t.clear(),t.renderBufferDirect(_,null,M,f,S,null)}function w(D,_,M,P){let V=null,N=M.isPointLight===!0?D.customDistanceMaterial:D.customDepthMaterial;if(N!==void 0)V=N;else if(V=M.isPointLight===!0?l:o,t.localClippingEnabled&&_.clipShadows===!0&&Array.isArray(_.clippingPlanes)&&_.clippingPlanes.length!==0||_.displacementMap&&_.displacementScale!==0||_.alphaMap&&_.alphaTest>0||_.map&&_.alphaTest>0||_.alphaToCoverage===!0){let W=V.uuid,rt=_.uuid,I=c[W];if(I===void 0)I={},c[W]=I;let Y=I[rt];if(Y===void 0)Y=V.clone(),I[rt]=Y,_.addEventListener("dispose",C);V=Y}if(V.visible=_.visible,V.wireframe=_.wireframe,P===ks)V.side=_.shadowSide!==null?_.shadowSide:_.side;else V.side=_.shadowSide!==null?_.shadowSide:d[_.side];if(V.alphaMap=_.alphaMap,V.alphaTest=_.alphaToCoverage===!0?.5:_.alphaTest,V.map=_.map,V.clipShadows=_.clipShadows,V.clippingPlanes=_.clippingPlanes,V.clipIntersection=_.clipIntersection,V.displacementMap=_.displacementMap,V.displacementScale=_.displacementScale,V.displacementBias=_.displacementBias,V.wireframeLinewidth=_.wireframeLinewidth,V.linewidth=_.linewidth,M.isPointLight===!0&&V.isMeshDistanceMaterial===!0){let W=t.properties.get(V);W.light=M}return V}function b(D,_,M,P,V,N){if(D.visible===!1)return;if(D.layers.test(V)&&(D.isMesh||D.isLine||D.isPoints)){if((D.castShadow||D.receiveShadow&&N===ks)&&(!D.frustumCulled||D.intersectsFrustum(i))){D.modelViewMatrix.multiplyMatrices(M.matrixWorldInverse,D.matrixWorld);let I=e.update(D),Y=D.material;if(Array.isArray(Y)){let j=I.groups;for(let k=0,J=j.length;k<J;k++){let nt=j[k],ot=Y[nt.materialIndex];if(ot&&ot.visible){let pt=w(D,ot,P,N);D.onBeforeShadow(t,D,_,M,I,pt,nt),t.renderBufferDirect(M,null,I,pt,D,nt),D.onAfterShadow(t,D,_,M,I,pt,nt)}}}else if(Y.visible){let j=w(D,Y,P,N);D.onBeforeShadow(t,D,_,M,I,j,null),t.renderBufferDirect(M,null,I,j,D,null),D.onAfterShadow(t,D,_,M,I,j,null)}}}let rt=D.children;for(let I=0,Y=rt.length;I<Y;I++)b(rt[I],_,M,P,V,N)}function C(D){D.target.removeEventListener("dispose",C);for(let M in c){let P=c[M],V=D.target.uuid;if(V in P)P[V].dispose(),delete P[V]}}}function zx(t,e){function n(){let L=!1,lt=new Ye,st=null,_t=new Ye(0,0,0,0);return{setMask:function(Mt){if(st!==Mt&&!L)t.colorMask(Mt,Mt,Mt,Mt),st=Mt},setLocked:function(Mt){L=Mt},setClear:function(Mt,Et,Wt,kt,It){if(It===!0)Mt*=kt,Et*=kt,Wt*=kt;if(lt.set(Mt,Et,Wt,kt),_t.equals(lt)===!1)t.clearColor(Mt,Et,Wt,kt),_t.copy(lt)},reset:function(){L=!1,st=null,_t.set(-1,0,0,0)}}}function i(){let L=!1,lt=!1,st=null,_t=null,Mt=null;return{setReversed:function(Et){if(lt!==Et){let Wt=e.get("EXT_clip_control");if(Et)Wt.clipControlEXT(Wt.LOWER_LEFT_EXT,Wt.ZERO_TO_ONE_EXT);else Wt.clipControlEXT(Wt.LOWER_LEFT_EXT,Wt.NEGATIVE_ONE_TO_ONE_EXT);lt=Et;let kt=Mt;Mt=null,this.setClear(kt)}},getReversed:function(){return lt},setTest:function(Et){if(Et)Ut(t.DEPTH_TEST);else xe(t.DEPTH_TEST)},setMask:function(Et){if(st!==Et&&!L)t.depthMask(Et),st=Et},setFunc:function(Et){if(lt)Et=Qu[Et];if(_t!==Et){switch(Et){case bu:t.depthFunc(t.NEVER);break;case Eu:t.depthFunc(t.ALWAYS);break;case Tu:t.depthFunc(t.LESS);break;case ul:t.depthFunc(t.LEQUAL);break;case wu:t.depthFunc(t.EQUAL);break;case Au:t.depthFunc(t.GEQUAL);break;case Ru:t.depthFunc(t.GREATER);break;case Cu:t.depthFunc(t.NOTEQUAL);break;default:t.depthFunc(t.LEQUAL)}_t=Et}},setLocked:function(Et){L=Et},setClear:function(Et){if(Mt!==Et){if(Mt=Et,lt)Et=1-Et;t.clearDepth(Et)}},reset:function(){L=!1,st=null,_t=null,Mt=null,lt=!1}}}function s(){let L=!1,lt=null,st=null,_t=null,Mt=null,Et=null,Wt=null,kt=null,It=null;return{setTest:function(qt){if(!L)if(qt)Ut(t.STENCIL_TEST);else xe(t.STENCIL_TEST)},setMask:function(qt){if(lt!==qt&&!L)t.stencilMask(qt),lt=qt},setFunc:function(qt,ce,Rt){if(st!==qt||_t!==ce||Mt!==Rt)t.stencilFunc(qt,ce,Rt),st=qt,_t=ce,Mt=Rt},setOp:function(qt,ce,Rt){if(Et!==qt||Wt!==ce||kt!==Rt)t.stencilOp(qt,ce,Rt),Et=qt,Wt=ce,kt=Rt},setLocked:function(qt){L=qt},setClear:function(qt){if(It!==qt)t.clearStencil(qt),It=qt},reset:function(){L=!1,lt=null,st=null,_t=null,Mt=null,Et=null,Wt=null,kt=null,It=null}}}let r=new n,a=new i,o=new s,l={},c=new WeakMap,u={},d={},h={},f=new WeakMap,g=[],S=null,p=!1,m=null,T=null,w=null,b=null,C=null,D=null,_=null,M=new ae(0,0,0),P=0,V=!1,N=null,W=null,rt=null,I=null,Y=null,j=t.getParameter(t.MAX_COMBINED_TEXTURE_IMAGE_UNITS),k=!1,J=0,nt=t.getParameter(t.VERSION);if(nt.indexOf("WebGL")!==-1)J=parseFloat(/^WebGL (\d)/.exec(nt)[1]),k=J>=1;else if(nt.indexOf("OpenGL ES")!==-1)J=parseFloat(/^OpenGL ES (\d)/.exec(nt)[1]),k=J>=2;let ot=null,pt={},Ft=t.getParameter(t.SCISSOR_BOX),ct=t.getParameter(t.VIEWPORT),mt=new Ye().fromArray(Ft),Bt=new Ye().fromArray(ct);function $t(L,lt,st,_t){let Mt=new Uint8Array(4),Et=t.createTexture();t.bindTexture(L,Et),t.texParameteri(L,t.TEXTURE_MIN_FILTER,t.NEAREST),t.texParameteri(L,t.TEXTURE_MAG_FILTER,t.NEAREST);for(let Wt=0;Wt<st;Wt++)if(L===t.TEXTURE_3D||L===t.TEXTURE_2D_ARRAY)t.texImage3D(lt,0,t.RGBA,1,1,_t,0,t.RGBA,t.UNSIGNED_BYTE,Mt);else t.texImage2D(lt+Wt,0,t.RGBA,1,1,0,t.RGBA,t.UNSIGNED_BYTE,Mt);return Et}let Yt={};Yt[t.TEXTURE_2D]=$t(t.TEXTURE_2D,t.TEXTURE_2D,1),Yt[t.TEXTURE_CUBE_MAP]=$t(t.TEXTURE_CUBE_MAP,t.TEXTURE_CUBE_MAP_POSITIVE_X,6),Yt[t.TEXTURE_2D_ARRAY]=$t(t.TEXTURE_2D_ARRAY,t.TEXTURE_2D_ARRAY,1,1),Yt[t.TEXTURE_3D]=$t(t.TEXTURE_3D,t.TEXTURE_3D,1,1),r.setClear(0,0,0,1),a.setClear(1),o.setClear(0),Ut(t.DEPTH_TEST),a.setFunc(ul),gt(!1),Vt(ll),Ut(t.CULL_FACE),St(ss);function Ut(L){if(u[L]!==!0)t.enable(L),u[L]=!0}function xe(L){if(u[L]!==!1)t.disable(L),u[L]=!1}function le(L,lt){if(h[L]!==lt){if(t.bindFramebuffer(L,lt),h[L]=lt,L===t.DRAW_FRAMEBUFFER)h[t.FRAMEBUFFER]=lt;if(L===t.FRAMEBUFFER)h[t.DRAW_FRAMEBUFFER]=lt;return!0}return!1}function Kt(L,lt){let st=g,_t=!1;if(L){if(st=f.get(lt),st===void 0)st=[],f.set(lt,st);let Mt=L.textures;if(st.length!==Mt.length||st[0]!==t.COLOR_ATTACHMENT0){for(let Et=0,Wt=Mt.length;Et<Wt;Et++)st[Et]=t.COLOR_ATTACHMENT0+Et;st.length=Mt.length,_t=!0}}else if(st[0]!==t.BACK)st[0]=t.BACK,_t=!0;if(_t)t.drawBuffers(st)}function de(L){if(S!==L)return t.useProgram(L),S=L,!0;return!1}let dt={[Vs]:t.FUNC_ADD,[au]:t.FUNC_SUBTRACT,[ou]:t.FUNC_REVERSE_SUBTRACT};dt[lu]=t.MIN,dt[cu]=t.MAX;let vt={[hu]:t.ZERO,[Ra]:t.ONE,[uu]:t.SRC_COLOR,[fu]:t.SRC_ALPHA,[vu]:t.SRC_ALPHA_SATURATE,[_u]:t.DST_COLOR,[mu]:t.DST_ALPHA,[du]:t.ONE_MINUS_SRC_COLOR,[pu]:t.ONE_MINUS_SRC_ALPHA,[xu]:t.ONE_MINUS_DST_COLOR,[gu]:t.ONE_MINUS_DST_ALPHA,[yu]:t.CONSTANT_COLOR,[Mu]:t.ONE_MINUS_CONSTANT_COLOR,[Ca]:t.CONSTANT_ALPHA,[Su]:t.ONE_MINUS_CONSTANT_ALPHA};function St(L,lt,st,_t,Mt,Et,Wt,kt,It,qt){if(L===ss){if(p===!0)xe(t.BLEND),p=!1;return}if(p===!1)Ut(t.BLEND),p=!0;if(L!==Aa){if(L!==m||qt!==V){if(T!==Vs||C!==Vs)t.blendEquation(t.FUNC_ADD),T=Vs,C=Vs;if(qt)switch(L){case yr:t.blendFuncSeparate(t.ONE,t.ONE_MINUS_SRC_ALPHA,t.ONE,t.ONE_MINUS_SRC_ALPHA);break;case Hs:t.blendFunc(t.ONE,t.ONE);break;case cl:t.blendFuncSeparate(t.ZERO,t.ONE_MINUS_SRC_COLOR,t.ZERO,t.ONE);break;case hl:t.blendFuncSeparate(t.DST_COLOR,t.ONE_MINUS_SRC_ALPHA,t.ZERO,t.ONE);break;default:ee("WebGLState: Invalid blending: ",L);break}else switch(L){case yr:t.blendFuncSeparate(t.SRC_ALPHA,t.ONE_MINUS_SRC_ALPHA,t.ONE,t.ONE_MINUS_SRC_ALPHA);break;case Hs:t.blendFuncSeparate(t.SRC_ALPHA,t.ONE,t.ONE,t.ONE);break;case cl:ee("WebGLState: SubtractiveBlending requires material.premultipliedAlpha = true");break;case hl:ee("WebGLState: MultiplyBlending requires material.premultipliedAlpha = true");break;default:ee("WebGLState: Invalid blending: ",L);break}w=null,b=null,D=null,_=null,M.set(0,0,0),P=0,m=L,V=qt}return}if(Mt=Mt||lt,Et=Et||st,Wt=Wt||_t,lt!==T||Mt!==C)t.blendEquationSeparate(dt[lt],dt[Mt]),T=lt,C=Mt;if(st!==w||_t!==b||Et!==D||Wt!==_)t.blendFuncSeparate(vt[st],vt[_t],vt[Et],vt[Wt]),w=st,b=_t,D=Et,_=Wt;if(kt.equals(M)===!1||It!==P)t.blendColor(kt.r,kt.g,kt.b,It),M.copy(kt),P=It;m=L,V=!1}function Nt(L,lt){L.side===Xn?xe(t.CULL_FACE):Ut(t.CULL_FACE);let st=L.side===xn;if(lt)st=!st;gt(st),L.blending===yr&&L.transparent===!1?St(ss):St(L.blending,L.blendEquation,L.blendSrc,L.blendDst,L.blendEquationAlpha,L.blendSrcAlpha,L.blendDstAlpha,L.blendColor,L.blendAlpha,L.premultipliedAlpha),a.setFunc(L.depthFunc),a.setTest(L.depthTest),a.setMask(L.depthWrite),r.setMask(L.colorWrite);let _t=L.stencilWrite;if(o.setTest(_t),_t)o.setMask(L.stencilWriteMask),o.setFunc(L.stencilFunc,L.stencilRef,L.stencilFuncMask),o.setOp(L.stencilFail,L.stencilZFail,L.stencilZPass);Qt(L.polygonOffset,L.polygonOffsetFactor,L.polygonOffsetUnits),L.alphaToCoverage===!0?Ut(t.SAMPLE_ALPHA_TO_COVERAGE):xe(t.SAMPLE_ALPHA_TO_COVERAGE)}function gt(L){if(N!==L){if(L)t.frontFace(t.CW);else t.frontFace(t.CCW);N=L}}function Vt(L){if(L!==iu){if(Ut(t.CULL_FACE),L!==W)if(L===ll)t.cullFace(t.BACK);else if(L===su)t.cullFace(t.FRONT);else t.cullFace(t.FRONT_AND_BACK)}else xe(t.CULL_FACE);W=L}function Ot(L){if(L!==rt){if(k)t.lineWidth(L);rt=L}}function Qt(L,lt,st){if(L){if(Ut(t.POLYGON_OFFSET_FILL),I!==lt||Y!==st){if(I=lt,Y=st,a.getReversed())lt=-lt,st=-st;t.polygonOffset(lt,st)}}else xe(t.POLYGON_OFFSET_FILL)}function he(L){if(L)Ut(t.SCISSOR_TEST);else xe(t.SCISSOR_TEST)}function Ae(L){if(L===void 0)L=t.TEXTURE0+j-1;if(ot!==L)t.activeTexture(L),ot=L}function O(L,lt,st){if(st===void 0)if(ot===null)st=t.TEXTURE0+j-1;else st=ot;let _t=pt[st];if(_t===void 0)_t={type:void 0,texture:void 0},pt[st]=_t;if(_t.type!==L||_t.texture!==lt){if(ot!==st)t.activeTexture(st),ot=st;t.bindTexture(L,lt||Yt[L]),_t.type=L,_t.texture=lt}}function $e(){let L=pt[ot];if(L!==void 0&&L.type!==void 0)t.bindTexture(L.type,null),L.type=void 0,L.texture=void 0}function se(){try{t.compressedTexImage2D(...arguments)}catch(L){ee("WebGLState:",L)}}function He(){try{t.compressedTexImage3D(...arguments)}catch(L){ee("WebGLState:",L)}}function At(){try{t.texSubImage2D(...arguments)}catch(L){ee("WebGLState:",L)}}function Ce(){try{t.texSubImage3D(...arguments)}catch(L){ee("WebGLState:",L)}}function Jt(){try{t.compressedTexSubImage2D(...arguments)}catch(L){ee("WebGLState:",L)}}function ne(){try{t.compressedTexSubImage3D(...arguments)}catch(L){ee("WebGLState:",L)}}function Ve(){try{t.texStorage2D(...arguments)}catch(L){ee("WebGLState:",L)}}function E(){try{t.texStorage3D(...arguments)}catch(L){ee("WebGLState:",L)}}function x(){try{t.texImage2D(...arguments)}catch(L){ee("WebGLState:",L)}}function q(){try{t.texImage3D(...arguments)}catch(L){ee("WebGLState:",L)}}function K(L){if(d[L]!==void 0)return d[L];else return t.getParameter(L)}function ht(L,lt){if(d[L]!==lt)t.pixelStorei(L,lt),d[L]=lt}function ft(L){if(mt.equals(L)===!1)t.scissor(L.x,L.y,L.z,L.w),mt.copy(L)}function it(L){if(Bt.equals(L)===!1)t.viewport(L.x,L.y,L.z,L.w),Bt.copy(L)}function tt(L,lt){let st=c.get(lt);if(st===void 0)st=new WeakMap,c.set(lt,st);let _t=st.get(L);if(_t===void 0)_t=t.getUniformBlockIndex(lt,L.name),t.uniformBlockBinding(lt,_t,_t),st.set(L,_t)}function at(L,lt,st){let Mt=c.get(lt).get(L);if(l[Mt]!==st)t.bindBufferBase(t.UNIFORM_BUFFER,Mt,st),l[Mt]=st}function yt(){t.disable(t.BLEND),t.disable(t.CULL_FACE),t.disable(t.DEPTH_TEST),t.disable(t.POLYGON_OFFSET_FILL),t.disable(t.SCISSOR_TEST),t.disable(t.STENCIL_TEST),t.disable(t.SAMPLE_ALPHA_TO_COVERAGE),t.blendEquation(t.FUNC_ADD),t.blendFunc(t.ONE,t.ZERO),t.blendFuncSeparate(t.ONE,t.ZERO,t.ONE,t.ZERO),t.blendColor(0,0,0,0),t.colorMask(!0,!0,!0,!0),t.clearColor(0,0,0,0),t.depthMask(!0),t.depthFunc(t.LESS),a.setReversed(!1),t.clearDepth(1),t.stencilMask(4294967295),t.stencilFunc(t.ALWAYS,0,4294967295),t.stencilOp(t.KEEP,t.KEEP,t.KEEP),t.clearStencil(0),t.cullFace(t.BACK),t.frontFace(t.CCW),t.polygonOffset(0,0),t.activeTexture(t.TEXTURE0),t.bindFramebuffer(t.FRAMEBUFFER,null),t.bindFramebuffer(t.DRAW_FRAMEBUFFER,null),t.bindFramebuffer(t.READ_FRAMEBUFFER,null),t.useProgram(null),t.lineWidth(1),t.scissor(0,0,t.canvas.width,t.canvas.height),t.viewport(0,0,t.canvas.width,t.canvas.height),t.pixelStorei(t.PACK_ALIGNMENT,4),t.pixelStorei(t.UNPACK_ALIGNMENT,4),t.pixelStorei(t.UNPACK_FLIP_Y_WEBGL,!1),t.pixelStorei(t.UNPACK_PREMULTIPLY_ALPHA_WEBGL,!1),t.pixelStorei(t.UNPACK_COLORSPACE_CONVERSION_WEBGL,t.BROWSER_DEFAULT_WEBGL),t.pixelStorei(t.PACK_ROW_LENGTH,0),t.pixelStorei(t.PACK_SKIP_PIXELS,0),t.pixelStorei(t.PACK_SKIP_ROWS,0),t.pixelStorei(t.UNPACK_ROW_LENGTH,0),t.pixelStorei(t.UNPACK_IMAGE_HEIGHT,0),t.pixelStorei(t.UNPACK_SKIP_PIXELS,0),t.pixelStorei(t.UNPACK_SKIP_ROWS,0),t.pixelStorei(t.UNPACK_SKIP_IMAGES,0),u={},d={},ot=null,pt={},h={},l={},f=new WeakMap,g=[],S=null,p=!1,m=null,T=null,w=null,b=null,C=null,D=null,_=null,M=new ae(0,0,0),P=0,V=!1,N=null,W=null,rt=null,I=null,Y=null,mt.set(0,0,t.canvas.width,t.canvas.height),Bt.set(0,0,t.canvas.width,t.canvas.height),r.reset(),a.reset(),o.reset()}return{buffers:{color:r,depth:a,stencil:o},enable:Ut,disable:xe,bindFramebuffer:le,drawBuffers:Kt,useProgram:de,setBlending:St,setMaterial:Nt,setFlipSided:gt,setCullFace:Vt,setLineWidth:Ot,setPolygonOffset:Qt,setScissorTest:he,activeTexture:Ae,bindTexture:O,unbindTexture:$e,compressedTexImage2D:se,compressedTexImage3D:He,texImage2D:x,texImage3D:q,pixelStorei:ht,getParameter:K,updateUBOMapping:tt,uniformBlockBinding:at,texStorage2D:Ve,texStorage3D:E,texSubImage2D:At,texSubImage3D:Ce,compressedTexSubImage2D:Jt,compressedTexSubImage3D:ne,scissor:ft,viewport:it,reset:yt}}function kx(t,e,n,i,s,r,a){let o=e.has("WEBGL_multisampled_render_to_texture")?e.get("WEBGL_multisampled_render_to_texture"):null,l=typeof navigator>"u"?!1:/OculusBrowser/g.test(navigator.userAgent),c=new bt,u=new WeakMap,d=new Set,h,f=new WeakMap,g=new Set,S=new FinalizationRegistry((E)=>g.delete(E)),p=!1;try{p=typeof OffscreenCanvas<"u"&&new OffscreenCanvas(1,1).getContext("2d")!==null}catch(E){}function m(E,x){return p?new OffscreenCanvas(E,x):mr("canvas")}function T(E,x,q){let K=1,ht=Ve(E);if(ht.width>q||ht.height>q)K=q/Math.max(ht.width,ht.height);if(K<1)if(typeof HTMLImageElement<"u"&&E instanceof HTMLImageElement||typeof HTMLCanvasElement<"u"&&E instanceof HTMLCanvasElement||typeof ImageBitmap<"u"&&E instanceof ImageBitmap||typeof VideoFrame<"u"&&E instanceof VideoFrame){let ft=Math.floor(K*ht.width),it=Math.floor(K*ht.height);if(h===void 0)h=m(ft,it);let tt=x?m(ft,it):h;return tt.width=ft,tt.height=it,tt.getContext("2d").drawImage(E,0,0,ft,it),te("WebGLRenderer: Texture has been resized from ("+ht.width+"x"+ht.height+") to ("+ft+"x"+it+")."),tt}else{if("data"in E)te("WebGLRenderer: Image in DataTexture is too big ("+ht.width+"x"+ht.height+").");return E}return E}function w(E){return E.generateMipmaps}function b(E){t.generateMipmap(E)}function C(E){if(E.isWebGLCubeRenderTarget)return t.TEXTURE_CUBE_MAP;if(E.isWebGL3DRenderTarget)return t.TEXTURE_3D;if(E.isWebGLArrayRenderTarget||E.isCompressedArrayTexture)return t.TEXTURE_2D_ARRAY;return t.TEXTURE_2D}function D(E,x,q,K,ht,ft=!1){if(E!==null){if(t[E]!==void 0)return t[E];te("WebGLRenderer: Attempt to use non-existing WebGL internal format '"+E+"'")}let it;if(K){if(it=e.get("EXT_texture_norm16"),!it)te("WebGLRenderer: Unable to use normalized textures without EXT_texture_norm16 extension")}let tt=x;if(x===t.RED){if(q===t.FLOAT)tt=t.R32F;if(q===t.HALF_FLOAT)tt=t.R16F;if(q===t.UNSIGNED_BYTE)tt=t.R8;if(q===t.UNSIGNED_SHORT&&it)tt=it.R16_EXT;if(q===t.SHORT&&it)tt=it.R16_SNORM_EXT}if(x===t.RED_INTEGER){if(q===t.UNSIGNED_BYTE)tt=t.R8UI;if(q===t.UNSIGNED_SHORT)tt=t.R16UI;if(q===t.UNSIGNED_INT)tt=t.R32UI;if(q===t.BYTE)tt=t.R8I;if(q===t.SHORT)tt=t.R16I;if(q===t.INT)tt=t.R32I}if(x===t.RG){if(q===t.FLOAT)tt=t.RG32F;if(q===t.HALF_FLOAT)tt=t.RG16F;if(q===t.UNSIGNED_BYTE)tt=t.RG8;if(q===t.UNSIGNED_SHORT&&it)tt=it.RG16_EXT;if(q===t.SHORT&&it)tt=it.RG16_SNORM_EXT}if(x===t.RG_INTEGER){if(q===t.UNSIGNED_BYTE)tt=t.RG8UI;if(q===t.UNSIGNED_SHORT)tt=t.RG16UI;if(q===t.UNSIGNED_INT)tt=t.RG32UI;if(q===t.BYTE)tt=t.RG8I;if(q===t.SHORT)tt=t.RG16I;if(q===t.INT)tt=t.RG32I}if(x===t.RGB_INTEGER){if(q===t.UNSIGNED_BYTE)tt=t.RGB8UI;if(q===t.UNSIGNED_SHORT)tt=t.RGB16UI;if(q===t.UNSIGNED_INT)tt=t.RGB32UI;if(q===t.BYTE)tt=t.RGB8I;if(q===t.SHORT)tt=t.RGB16I;if(q===t.INT)tt=t.RGB32I}if(x===t.RGBA_INTEGER){if(q===t.UNSIGNED_BYTE)tt=t.RGBA8UI;if(q===t.UNSIGNED_SHORT)tt=t.RGBA16UI;if(q===t.UNSIGNED_INT)tt=t.RGBA32UI;if(q===t.BYTE)tt=t.RGBA8I;if(q===t.SHORT)tt=t.RGBA16I;if(q===t.INT)tt=t.RGBA32I}if(x===t.RGB){if(q===t.UNSIGNED_SHORT&&it)tt=it.RGB16_EXT;if(q===t.SHORT&&it)tt=it.RGB16_SNORM_EXT;if(q===t.UNSIGNED_INT_5_9_9_9_REV)tt=t.RGB9_E5;if(q===t.UNSIGNED_INT_10F_11F_11F_REV)tt=t.R11F_G11F_B10F}if(x===t.RGBA){let at=ft?nc:Se.getTransfer(ht);if(q===t.FLOAT)tt=t.RGBA32F;if(q===t.HALF_FLOAT)tt=t.RGBA16F;if(q===t.UNSIGNED_BYTE)tt=at===Fe?t.SRGB8_ALPHA8:t.RGBA8;if(q===t.UNSIGNED_SHORT&&it)tt=it.RGBA16_EXT;if(q===t.SHORT&&it)tt=it.RGBA16_SNORM_EXT;if(q===t.UNSIGNED_SHORT_4_4_4_4)tt=t.RGBA4;if(q===t.UNSIGNED_SHORT_5_5_5_1)tt=t.RGB5_A1}if(tt===t.R16F||tt===t.R32F||tt===t.RG16F||tt===t.RG32F||tt===t.RGBA16F||tt===t.RGBA32F)e.get("EXT_color_buffer_float");return tt}function _(E,x){let q;if(E){if(x===null||x===Hi||x===rs)q=t.DEPTH24_STENCIL8;else if(x===Ai)q=t.DEPTH32F_STENCIL8;else if(x===Er)q=t.DEPTH24_STENCIL8,te("DepthTexture: 16 bit depth attachment is not supported with stencil. Using 24-bit attachment.")}else if(x===null||x===Hi||x===rs)q=t.DEPTH_COMPONENT24;else if(x===Ai)q=t.DEPTH_COMPONENT32F;else if(x===Er)q=t.DEPTH_COMPONENT16;return q}function M(E,x){if(w(E)===!0||E.isFramebufferTexture&&E.minFilter!==ki&&E.minFilter!==bn)return Math.log2(Math.max(x.width,x.height))+1;else if(E.mipmaps.length>0)return E.mipmaps.length;else if(E.isCompressedTexture&&Array.isArray(E.image))return x.mipmaps.length;else return 1}function P(E){let x=new WeakRef(E);i.get(E).__ref=x,g.add(x),S.register(E,x,x)}function V(E){let x=i.get(E).__ref;if(x===void 0)return;g.delete(x),S.unregister(x)}function N(E){rt(E.target)}function W(E){I(E.target)}function rt(E){if(E.removeEventListener("dispose",N),V(E),j(E),E.isVideoTexture)u.delete(E);if(E.isHTMLTexture)d.delete(E)}function I(E){E.removeEventListener("dispose",W),V(E),J(E)}function Y(){for(let E of g){let x=E.deref();if(x===void 0)continue;if(x.isRenderTarget===!0)I(x);else rt(x)}g.clear(),d.clear()}function j(E){let x=i.get(E);if(x.__webglInit===void 0)return;let q=E.source,K=f.get(q);if(K){let ht=K[x.__cacheKey];if(ht.usedTimes--,ht.usedTimes===0)k(E);if(Object.keys(K).length===0)f.delete(q)}i.remove(E)}function k(E){let x=i.get(E);t.deleteTexture(x.__webglTexture);let q=E.source,K=f.get(q);delete K[x.__cacheKey],a.memory.textures--}function J(E){let x=i.get(E);if(x.__depthDisposeCallback)x.__depthDisposeCallback();let q=E.depthTexture;if(q&&q.renderTarget===E)rt(q);if(E.isWebGLCubeRenderTarget)for(let ht=0;ht<6;ht++){if(Array.isArray(x.__webglFramebuffer[ht]))for(let ft=0;ft<x.__webglFramebuffer[ht].length;ft++)t.deleteFramebuffer(x.__webglFramebuffer[ht][ft]);else t.deleteFramebuffer(x.__webglFramebuffer[ht]);if(x.__webglDepthbuffer)t.deleteRenderbuffer(x.__webglDepthbuffer[ht])}else{if(Array.isArray(x.__webglFramebuffer))for(let ht=0;ht<x.__webglFramebuffer.length;ht++)t.deleteFramebuffer(x.__webglFramebuffer[ht]);else t.deleteFramebuffer(x.__webglFramebuffer);if(x.__webglDepthbuffer)t.deleteRenderbuffer(x.__webglDepthbuffer);if(x.__webglMultisampledFramebuffer)t.deleteFramebuffer(x.__webglMultisampledFramebuffer);if(x.__webglColorRenderbuffer){for(let ht=0;ht<x.__webglColorRenderbuffer.length;ht++)if(x.__webglColorRenderbuffer[ht])t.deleteRenderbuffer(x.__webglColorRenderbuffer[ht])}if(x.__webglDepthRenderbuffer)t.deleteRenderbuffer(x.__webglDepthRenderbuffer)}let K=E.textures;for(let ht=0,ft=K.length;ht<ft;ht++){let it=i.get(K[ht]);if(it.__webglTexture)t.deleteTexture(it.__webglTexture),a.memory.textures--;i.remove(K[ht])}i.remove(E)}let nt=0;function ot(){nt=0}function pt(){return nt}function Ft(E){nt=E}function ct(){let E=nt;if(E>=s.maxTextures)te("WebGLTextures: Trying to use "+(E+1)+" texture units while this GPU supports only "+s.maxTextures);return nt+=1,E}function mt(E){let x=[];return x.push(E.wrapS),x.push(E.wrapT),x.push(E.wrapR||0),x.push(E.magFilter),x.push(E.minFilter),x.push(E.anisotropy),x.push(E.internalFormat),x.push(E.format),x.push(E.type),x.push(E.generateMipmaps),x.push(E.mipmapsAutoUpdate),x.push(E.premultiplyAlpha),x.push(E.flipY),x.push(E.unpackAlignment),x.push(E.colorSpace),x.join()}function Bt(E,x){let q=i.get(E);if(E.isVideoTexture)Jt(E);if(E.isRenderTargetTexture===!1&&E.isExternalTexture!==!0&&E.version>0&&q.__version!==E.version){let K=E.image;if(K===null)te("WebGLRenderer: Texture marked for update but no image data found.");else if(K.complete===!1)te("WebGLRenderer: Texture marked for update but image is incomplete");else{Nt(q,E,x);return}}else if(E.isExternalTexture)q.__webglTexture=E.sourceTexture?E.sourceTexture:null;n.bindTexture(t.TEXTURE_2D,q.__webglTexture,t.TEXTURE0+x)}function $t(E,x){let q=i.get(E);if(E.isRenderTargetTexture===!1&&E.version>0&&q.__version!==E.version){Nt(q,E,x);return}else if(E.isExternalTexture)q.__webglTexture=E.sourceTexture?E.sourceTexture:null;n.bindTexture(t.TEXTURE_2D_ARRAY,q.__webglTexture,t.TEXTURE0+x)}function Yt(E,x){let q=i.get(E);if(E.isRenderTargetTexture===!1&&E.version>0&&q.__version!==E.version){Nt(q,E,x);return}n.bindTexture(t.TEXTURE_3D,q.__webglTexture,t.TEXTURE0+x)}function Ut(E,x){let q=i.get(E);if(E.version>0&&q.__version!==E.version){gt(q,E,x);return}n.bindTexture(t.TEXTURE_CUBE_MAP,q.__webglTexture,t.TEXTURE0+x)}let xe={[Nu]:t.REPEAT,[La]:t.CLAMP_TO_EDGE,[Du]:t.MIRRORED_REPEAT},le={[ki]:t.NEAREST,[Uu]:t.NEAREST_MIPMAP_NEAREST,[br]:t.NEAREST_MIPMAP_LINEAR,[bn]:t.LINEAR,[Na]:t.LINEAR_MIPMAP_NEAREST,[Gi]:t.LINEAR_MIPMAP_LINEAR},Kt={[Wu]:t.NEVER,[rc]:t.ALWAYS,[Xu]:t.LESS,[ic]:t.LEQUAL,[qu]:t.EQUAL,[sc]:t.GEQUAL,[Yu]:t.GREATER,[Zu]:t.NOTEQUAL};function de(E,x){if(x.type===Ai&&e.has("OES_texture_float_linear")===!1&&(x.magFilter===bn||x.magFilter===Na||x.magFilter===br||x.magFilter===Gi||x.minFilter===bn||x.minFilter===Na||x.minFilter===br||x.minFilter===Gi))te("WebGLRenderer: Unable to use linear filtering with floating point textures. OES_texture_float_linear not supported on this device.");if(t.texParameteri(E,t.TEXTURE_WRAP_S,xe[x.wrapS]),t.texParameteri(E,t.TEXTURE_WRAP_T,xe[x.wrapT]),E===t.TEXTURE_3D||E===t.TEXTURE_2D_ARRAY)t.texParameteri(E,t.TEXTURE_WRAP_R,xe[x.wrapR]);if(t.texParameteri(E,t.TEXTURE_MAG_FILTER,le[x.magFilter]),t.texParameteri(E,t.TEXTURE_MIN_FILTER,le[x.minFilter]),x.compareFunction)t.texParameteri(E,t.TEXTURE_COMPARE_MODE,t.COMPARE_REF_TO_TEXTURE),t.texParameteri(E,t.TEXTURE_COMPARE_FUNC,Kt[x.compareFunction]);if(e.has("EXT_texture_filter_anisotropic")===!0){if(x.magFilter===ki)return;if(x.minFilter!==br&&x.minFilter!==Gi)return;if(x.type===Ai&&e.has("OES_texture_float_linear")===!1)return;if(x.anisotropy>1||i.get(x).__currentAnisotropy){let q=e.get("EXT_texture_filter_anisotropic");t.texParameterf(E,q.TEXTURE_MAX_ANISOTROPY_EXT,Math.min(x.anisotropy,s.getMaxAnisotropy())),i.get(x).__currentAnisotropy=x.anisotropy}}}function dt(E,x){let q=!1;if(E.__webglInit===void 0)E.__webglInit=!0,x.addEventListener("dispose",N),P(x);let K=x.source,ht=f.get(K);if(ht===void 0)ht={},f.set(K,ht);let ft=mt(x);if(ft!==E.__cacheKey){if(ht[ft]===void 0)ht[ft]={texture:t.createTexture(),usedTimes:0},a.memory.textures++,q=!0;ht[ft].usedTimes++;let it=ht[E.__cacheKey];if(it!==void 0){if(ht[E.__cacheKey].usedTimes--,it.usedTimes===0)k(x)}E.__cacheKey=ft,E.__webglTexture=ht[ft].texture}return q}function vt(E,x,q){return Math.floor(Math.floor(E/q)/x)}function St(E,x,q,K){let ft=E.updateRanges;if(ft.length===0)n.texSubImage2D(t.TEXTURE_2D,0,0,0,x.width,x.height,q,K,x.data);else{ft.sort((L,lt)=>L.start-lt.start);let it=0;for(let L=1;L<ft.length;L++){let lt=ft[it],st=ft[L],_t=lt.start+lt.count,Mt=vt(st.start,x.width,4),Et=vt(lt.start,x.width,4);if(st.start<=_t+1&&Mt===Et&&vt(st.start+st.count-1,x.width,4)===Mt)lt.count=Math.max(lt.count,st.start+st.count-lt.start);else++it,ft[it]=st}ft.length=it+1;let tt=n.getParameter(t.UNPACK_ROW_LENGTH),at=n.getParameter(t.UNPACK_SKIP_PIXELS),yt=n.getParameter(t.UNPACK_SKIP_ROWS);n.pixelStorei(t.UNPACK_ROW_LENGTH,x.width);for(let L=0,lt=ft.length;L<lt;L++){let st=ft[L],_t=Math.floor(st.start/4),Mt=Math.ceil(st.count/4),Et=_t%x.width,Wt=Math.floor(_t/x.width),kt=Mt,It=1;n.pixelStorei(t.UNPACK_SKIP_PIXELS,Et),n.pixelStorei(t.UNPACK_SKIP_ROWS,Wt),n.texSubImage2D(t.TEXTURE_2D,0,Et,Wt,kt,1,q,K,x.data)}E.clearUpdateRanges(),n.pixelStorei(t.UNPACK_ROW_LENGTH,tt),n.pixelStorei(t.UNPACK_SKIP_PIXELS,at),n.pixelStorei(t.UNPACK_SKIP_ROWS,yt)}}function Nt(E,x,q){let K=t.TEXTURE_2D;if(x.isDataArrayTexture||x.isCompressedArrayTexture)K=t.TEXTURE_2D_ARRAY;if(x.isData3DTexture)K=t.TEXTURE_3D;let ht=dt(E,x),ft=x.source;n.bindTexture(K,E.__webglTexture,t.TEXTURE0+q);let it=i.get(ft);if(ft.version!==it.__version||ht===!0){if(n.activeTexture(t.TEXTURE0+q),(typeof ImageBitmap<"u"&&x.image instanceof ImageBitmap)===!1){let It=Se.getPrimaries(Se.workingColorSpace),qt=x.colorSpace===os?null:Se.getPrimaries(x.colorSpace),ce=x.colorSpace===os||It===qt?t.NONE:t.BROWSER_DEFAULT_WEBGL;n.pixelStorei(t.UNPACK_FLIP_Y_WEBGL,x.flipY),n.pixelStorei(t.UNPACK_PREMULTIPLY_ALPHA_WEBGL,x.premultiplyAlpha),n.pixelStorei(t.UNPACK_COLORSPACE_CONVERSION_WEBGL,ce)}n.pixelStorei(t.UNPACK_ALIGNMENT,x.unpackAlignment);let at=T(x.image,!1,s.maxTextureSize);at=ne(x,at);let yt=r.convert(x.format,x.colorSpace),L=r.convert(x.type),lt=D(x.internalFormat,yt,L,x.normalized,x.colorSpace,x.isVideoTexture);de(K,x);let st,_t=x.mipmaps,Mt=x.isVideoTexture!==!0,Et=it.__version===void 0||ht===!0,Wt=ft.dataReady,kt=M(x,at);if(x.isDepthTexture){if(lt=_(x.format===Vi,x.type),Et)if(Mt)n.texStorage2D(t.TEXTURE_2D,1,lt,at.width,at.height);else n.texImage2D(t.TEXTURE_2D,0,lt,at.width,at.height,0,yt,L,null)}else if(x.isDataTexture)if(_t.length>0){if(Mt&&Et)n.texStorage2D(t.TEXTURE_2D,kt,lt,_t[0].width,_t[0].height);for(let It=0,qt=_t.length;It<qt;It++)if(st=_t[It],Mt){if(Wt)n.texSubImage2D(t.TEXTURE_2D,It,0,0,st.width,st.height,yt,L,st.data)}else n.texImage2D(t.TEXTURE_2D,It,lt,st.width,st.height,0,yt,L,st.data);x.generateMipmaps=!1}else if(Mt){if(Et)n.texStorage2D(t.TEXTURE_2D,kt,lt,at.width,at.height);if(Wt)St(x,at,yt,L)}else n.texImage2D(t.TEXTURE_2D,0,lt,at.width,at.height,0,yt,L,at.data);else if(x.isCompressedTexture)if(x.isCompressedArrayTexture){if(Mt&&Et)n.texStorage3D(t.TEXTURE_2D_ARRAY,kt,lt,_t[0].width,_t[0].height,at.depth);for(let It=0,qt=_t.length;It<qt;It++)if(st=_t[It],x.format!==Ri)if(yt!==null)if(Mt){if(Wt)if(x.layerUpdates.size>0){let ce=zc(st.width,st.height,x.format,x.type);for(let Rt of x.layerUpdates){let Ee=st.data.subarray(Rt*ce/st.data.BYTES_PER_ELEMENT,(Rt+1)*ce/st.data.BYTES_PER_ELEMENT);n.compressedTexSubImage3D(t.TEXTURE_2D_ARRAY,It,0,0,Rt,st.width,st.height,1,yt,Ee)}}else n.compressedTexSubImage3D(t.TEXTURE_2D_ARRAY,It,0,0,0,st.width,st.height,at.depth,yt,st.data)}else n.compressedTexImage3D(t.TEXTURE_2D_ARRAY,It,lt,st.width,st.height,at.depth,0,st.data,0,0);else te("WebGLRenderer: Attempt to load unsupported compressed texture format in .uploadTexture()");else if(Mt){if(Wt)n.texSubImage3D(t.TEXTURE_2D_ARRAY,It,0,0,0,st.width,st.height,at.depth,yt,L,st.data)}else n.texImage3D(t.TEXTURE_2D_ARRAY,It,lt,st.width,st.height,at.depth,0,yt,L,st.data);if(x.layerUpdates.size>0)x.clearLayerUpdates()}else{if(Mt&&Et)n.texStorage2D(t.TEXTURE_2D,kt,lt,_t[0].width,_t[0].height);for(let It=0,qt=_t.length;It<qt;It++)if(st=_t[It],x.format!==Ri)if(yt!==null)if(Mt){if(Wt)n.compressedTexSubImage2D(t.TEXTURE_2D,It,0,0,st.width,st.height,yt,st.data)}else n.compressedTexImage2D(t.TEXTURE_2D,It,lt,st.width,st.height,0,st.data);else te("WebGLRenderer: Attempt to load unsupported compressed texture format in .uploadTexture()");else if(Mt){if(Wt)n.texSubImage2D(t.TEXTURE_2D,It,0,0,st.width,st.height,yt,L,st.data)}else n.texImage2D(t.TEXTURE_2D,It,lt,st.width,st.height,0,yt,L,st.data)}else if(x.isDataArrayTexture)if(Mt){if(Et)n.texStorage3D(t.TEXTURE_2D_ARRAY,kt,lt,at.width,at.height,at.depth);if(Wt)if(x.layerUpdates.size>0){let It=zc(at.width,at.height,x.format,x.type);for(let qt of x.layerUpdates){let ce=at.data.subarray(qt*It/at.data.BYTES_PER_ELEMENT,(qt+1)*It/at.data.BYTES_PER_ELEMENT);n.texSubImage3D(t.TEXTURE_2D_ARRAY,0,0,0,qt,at.width,at.height,1,yt,L,ce)}x.clearLayerUpdates()}else n.texSubImage3D(t.TEXTURE_2D_ARRAY,0,0,0,0,at.width,at.height,at.depth,yt,L,at.data)}else n.texImage3D(t.TEXTURE_2D_ARRAY,0,lt,at.width,at.height,at.depth,0,yt,L,at.data);else if(x.isData3DTexture)if(Mt){if(Et)n.texStorage3D(t.TEXTURE_3D,kt,lt,at.width,at.height,at.depth);if(Wt)n.texSubImage3D(t.TEXTURE_3D,0,0,0,0,at.width,at.height,at.depth,yt,L,at.data)}else n.texImage3D(t.TEXTURE_3D,0,lt,at.width,at.height,at.depth,0,yt,L,at.data);else if(x.isFramebufferTexture){if(Et)if(Mt)n.texStorage2D(t.TEXTURE_2D,kt,lt,at.width,at.height);else{let It=at.width,qt=at.height;for(let ce=0;ce<kt;ce++)n.texImage2D(t.TEXTURE_2D,ce,lt,It,qt,0,yt,L,null),It>>=1,qt>>=1}}else if(x.isHTMLTexture){if("texElementImage2D"in t){let It=t.canvas;if(!It.hasAttribute("layoutsubtree"))It.setAttribute("layoutsubtree","true");if(at.parentNode!==It){It.appendChild(at),d.add(x),It.onpaint=(qt)=>{let ce=qt.changedElements;for(let Rt of d)if(ce.includes(Rt.image))Rt.needsUpdate=!0},It.requestPaint();return}if(t.texElementImage2D.length===3)t.texElementImage2D(t.TEXTURE_2D,t.RGBA8,at);else{let{RGBA:ce,RGBA:Rt,UNSIGNED_BYTE:Ee}=t;t.texElementImage2D(t.TEXTURE_2D,0,ce,Rt,Ee,at)}t.texParameteri(t.TEXTURE_2D,t.TEXTURE_MIN_FILTER,t.LINEAR),t.texParameteri(t.TEXTURE_2D,t.TEXTURE_WRAP_S,t.CLAMP_TO_EDGE),t.texParameteri(t.TEXTURE_2D,t.TEXTURE_WRAP_T,t.CLAMP_TO_EDGE)}}else if(_t.length>0){if(Mt&&Et){let It=Ve(_t[0]);n.texStorage2D(t.TEXTURE_2D,kt,lt,It.width,It.height)}for(let It=0,qt=_t.length;It<qt;It++)if(st=_t[It],Mt){if(Wt)n.texSubImage2D(t.TEXTURE_2D,It,0,0,yt,L,st)}else n.texImage2D(t.TEXTURE_2D,It,lt,yt,L,st);x.generateMipmaps=!1}else if(Mt){if(Et){let It=Ve(at);n.texStorage2D(t.TEXTURE_2D,kt,lt,It.width,It.height)}if(Wt)n.texSubImage2D(t.TEXTURE_2D,0,0,0,yt,L,at)}else n.texImage2D(t.TEXTURE_2D,0,lt,yt,L,at);if(w(x)&&x.mipmapsAutoUpdate===!0)b(K);if(it.__version=ft.version,x.onUpdate)x.onUpdate(x)}E.__version=x.version}function gt(E,x,q){if(x.image.length!==6)return;let K=dt(E,x),ht=x.source;n.bindTexture(t.TEXTURE_CUBE_MAP,E.__webglTexture,t.TEXTURE0+q);let ft=i.get(ht);if(ht.version!==ft.__version||K===!0){n.activeTexture(t.TEXTURE0+q);let it=Se.getPrimaries(Se.workingColorSpace),tt=x.colorSpace===os?null:Se.getPrimaries(x.colorSpace),at=x.colorSpace===os||it===tt?t.NONE:t.BROWSER_DEFAULT_WEBGL;n.pixelStorei(t.UNPACK_FLIP_Y_WEBGL,x.flipY),n.pixelStorei(t.UNPACK_PREMULTIPLY_ALPHA_WEBGL,x.premultiplyAlpha),n.pixelStorei(t.UNPACK_ALIGNMENT,x.unpackAlignment),n.pixelStorei(t.UNPACK_COLORSPACE_CONVERSION_WEBGL,at);let yt=x.isCompressedTexture||x.image[0].isCompressedTexture,L=x.image[0]&&x.image[0].isDataTexture,lt=[];for(let Rt=0;Rt<6;Rt++){if(!yt&&!L)lt[Rt]=T(x.image[Rt],!0,s.maxCubemapSize);else lt[Rt]=L?x.image[Rt].image:x.image[Rt];lt[Rt]=ne(x,lt[Rt])}let st=lt[0],_t=r.convert(x.format,x.colorSpace),Mt=r.convert(x.type),Et=D(x.internalFormat,_t,Mt,x.normalized,x.colorSpace),Wt=x.isVideoTexture!==!0,kt=ft.__version===void 0||K===!0,It=ht.dataReady,qt=M(x,st);de(t.TEXTURE_CUBE_MAP,x);let ce;if(x.isDepthTexture){if(Et=_(x.format===Vi,x.type),kt)if(Wt)n.texStorage2D(t.TEXTURE_CUBE_MAP,1,Et,st.width,st.height);else for(let Rt=0;Rt<6;Rt++)n.texImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,0,Et,st.width,st.height,0,_t,Mt,null)}else if(yt){if(Wt&&kt)n.texStorage2D(t.TEXTURE_CUBE_MAP,qt,Et,st.width,st.height);for(let Rt=0;Rt<6;Rt++){ce=lt[Rt].mipmaps;for(let Ee=0;Ee<ce.length;Ee++){let Be=ce[Ee];if(x.format!==Ri)if(_t!==null)if(Wt){if(It)n.compressedTexSubImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,Ee,0,0,Be.width,Be.height,_t,Be.data)}else n.compressedTexImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,Ee,Et,Be.width,Be.height,0,Be.data);else te("WebGLRenderer: Attempt to load unsupported compressed texture format in .setTextureCube()");else if(Wt){if(It)n.texSubImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,Ee,0,0,Be.width,Be.height,_t,Mt,Be.data)}else n.texImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,Ee,Et,Be.width,Be.height,0,_t,Mt,Be.data)}}}else{if(ce=x.mipmaps,Wt&&kt){if(ce.length>0)qt++;let Rt=Ve(lt[0]);n.texStorage2D(t.TEXTURE_CUBE_MAP,qt,Et,Rt.width,Rt.height)}for(let Rt=0;Rt<6;Rt++)if(L){if(Wt){if(It)n.texSubImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,0,0,0,lt[Rt].width,lt[Rt].height,_t,Mt,lt[Rt].data)}else n.texImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,0,Et,lt[Rt].width,lt[Rt].height,0,_t,Mt,lt[Rt].data);for(let Ee=0;Ee<ce.length;Ee++){let yn=ce[Ee].image[Rt].image;if(Wt){if(It)n.texSubImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,Ee+1,0,0,yn.width,yn.height,_t,Mt,yn.data)}else n.texImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,Ee+1,Et,yn.width,yn.height,0,_t,Mt,yn.data)}}else{if(Wt){if(It)n.texSubImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,0,0,0,_t,Mt,lt[Rt])}else n.texImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,0,Et,_t,Mt,lt[Rt]);for(let Ee=0;Ee<ce.length;Ee++){let Be=ce[Ee];if(Wt){if(It)n.texSubImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,Ee+1,0,0,_t,Mt,Be.image[Rt])}else n.texImage2D(t.TEXTURE_CUBE_MAP_POSITIVE_X+Rt,Ee+1,Et,_t,Mt,Be.image[Rt])}}}if(w(x)&&x.mipmapsAutoUpdate===!0)b(t.TEXTURE_CUBE_MAP);if(ft.__version=ht.version,x.onUpdate)x.onUpdate(x)}E.__version=x.version}function Vt(E,x,q,K,ht,ft){let it=r.convert(q.format,q.colorSpace),tt=r.convert(q.type),at=D(q.internalFormat,it,tt,q.normalized,q.colorSpace),yt=i.get(x),L=i.get(q);if(L.__renderTarget=x,!yt.__hasExternalTextures){let lt=Math.max(1,x.width>>ft),st=Math.max(1,x.height>>ft);if(ht===t.TEXTURE_3D||ht===t.TEXTURE_2D_ARRAY)n.texImage3D(ht,ft,at,lt,st,x.depth,0,it,tt,null);else n.texImage2D(ht,ft,at,lt,st,0,it,tt,null)}if(n.bindFramebuffer(t.FRAMEBUFFER,E),Ce(x))o.framebufferTexture2DMultisampleEXT(t.FRAMEBUFFER,K,ht,L.__webglTexture,0,At(x));else if(ht===t.TEXTURE_2D||ht>=t.TEXTURE_CUBE_MAP_POSITIVE_X&&ht<=t.TEXTURE_CUBE_MAP_NEGATIVE_Z)t.framebufferTexture2D(t.FRAMEBUFFER,K,ht,L.__webglTexture,ft);n.bindFramebuffer(t.FRAMEBUFFER,null)}function Ot(E,x,q){if(t.bindRenderbuffer(t.RENDERBUFFER,E),x.depthBuffer){let K=x.depthTexture,ht=K&&K.isDepthTexture?K.type:null,ft=_(x.stencilBuffer,ht),it=x.stencilBuffer?t.DEPTH_STENCIL_ATTACHMENT:t.DEPTH_ATTACHMENT;if(Ce(x))o.renderbufferStorageMultisampleEXT(t.RENDERBUFFER,At(x),ft,x.width,x.height);else if(q)t.renderbufferStorageMultisample(t.RENDERBUFFER,At(x),ft,x.width,x.height);else t.renderbufferStorage(t.RENDERBUFFER,ft,x.width,x.height);t.framebufferRenderbuffer(t.FRAMEBUFFER,it,t.RENDERBUFFER,E)}else{let K=x.textures;for(let ht=0;ht<K.length;ht++){let ft=K[ht],it=r.convert(ft.format,ft.colorSpace),tt=r.convert(ft.type),at=D(ft.internalFormat,it,tt,ft.normalized,ft.colorSpace);if(Ce(x))o.renderbufferStorageMultisampleEXT(t.RENDERBUFFER,At(x),at,x.width,x.height);else if(q)t.renderbufferStorageMultisample(t.RENDERBUFFER,At(x),at,x.width,x.height);else t.renderbufferStorage(t.RENDERBUFFER,at,x.width,x.height)}}t.bindRenderbuffer(t.RENDERBUFFER,null)}function Qt(E,x,q){let K=x.isWebGLCubeRenderTarget===!0;if(n.bindFramebuffer(t.FRAMEBUFFER,E),!(x.depthTexture&&x.depthTexture.isDepthTexture))throw Error("THREE.WebGLTextures: renderTarget.depthTexture must be an instance of THREE.DepthTexture.");let ht=i.get(x.depthTexture);ht.__renderTarget=x;let ft=K?x.depthTexture.image[0]:x.depthTexture.image;if(!ht.__webglTexture||ft.width!==x.width||ft.height!==x.height)ft.width=x.width,ft.height=x.height,x.depthTexture.needsUpdate=!0;if(K)Ut(x.depthTexture,0);else Bt(x.depthTexture,0);let it=ht.__webglTexture,tt=At(x),at=K?t.TEXTURE_CUBE_MAP_POSITIVE_X+q:t.TEXTURE_2D,yt=x.depthTexture.format===Vi?t.DEPTH_STENCIL_ATTACHMENT:t.DEPTH_ATTACHMENT;if(x.depthTexture.format===Xs)if(Ce(x))o.framebufferTexture2DMultisampleEXT(t.FRAMEBUFFER,yt,at,it,0,tt);else t.framebufferTexture2D(t.FRAMEBUFFER,yt,at,it,0);else if(x.depthTexture.format===Vi)if(Ce(x))o.framebufferTexture2DMultisampleEXT(t.FRAMEBUFFER,yt,at,it,0,tt);else t.framebufferTexture2D(t.FRAMEBUFFER,yt,at,it,0);else throw Error("THREE.WebGLTextures: Unknown depthTexture format.")}function he(E){let x=i.get(E),q=E.isWebGLCubeRenderTarget===!0;if(x.__boundDepthTexture!==E.depthTexture){let K=E.depthTexture;if(x.__depthDisposeCallback)x.__depthDisposeCallback();if(K){let ht=()=>{delete x.__boundDepthTexture,delete x.__depthDisposeCallback,K.removeEventListener("dispose",ht)};K.addEventListener("dispose",ht),x.__depthDisposeCallback=ht}x.__boundDepthTexture=K}if(E.depthTexture&&!x.__autoAllocateDepthBuffer)if(q)for(let K=0;K<6;K++)Qt(x.__webglFramebuffer[K],E,K);else if(E.texture.mipmaps.length>0)Qt(x.__webglFramebuffer[0],E,0);else Qt(x.__webglFramebuffer,E,0);else if(q){x.__webglDepthbuffer=[];for(let K=0;K<6;K++)if(n.bindFramebuffer(t.FRAMEBUFFER,x.__webglFramebuffer[K]),x.__webglDepthbuffer[K]===void 0)x.__webglDepthbuffer[K]=t.createRenderbuffer(),Ot(x.__webglDepthbuffer[K],E,!1);else{let ht=E.stencilBuffer?t.DEPTH_STENCIL_ATTACHMENT:t.DEPTH_ATTACHMENT,ft=x.__webglDepthbuffer[K];t.bindRenderbuffer(t.RENDERBUFFER,ft),t.framebufferRenderbuffer(t.FRAMEBUFFER,ht,t.RENDERBUFFER,ft)}}else{if(E.texture.mipmaps.length>0)n.bindFramebuffer(t.FRAMEBUFFER,x.__webglFramebuffer[0]);else n.bindFramebuffer(t.FRAMEBUFFER,x.__webglFramebuffer);if(x.__webglDepthbuffer===void 0)x.__webglDepthbuffer=t.createRenderbuffer(),Ot(x.__webglDepthbuffer,E,!1);else{let ht=E.stencilBuffer?t.DEPTH_STENCIL_ATTACHMENT:t.DEPTH_ATTACHMENT,ft=x.__webglDepthbuffer;t.bindRenderbuffer(t.RENDERBUFFER,ft),t.framebufferRenderbuffer(t.FRAMEBUFFER,ht,t.RENDERBUFFER,ft)}}n.bindFramebuffer(t.FRAMEBUFFER,null)}function Ae(E,x,q){let K=i.get(E);if(x!==void 0)Vt(K.__webglFramebuffer,E,E.texture,t.COLOR_ATTACHMENT0,t.TEXTURE_2D,0);if(q!==void 0)he(E)}function O(E){let x=E.texture,q=i.get(E),K=i.get(x);E.addEventListener("dispose",W),P(E);let ht=E.textures,ft=E.isWebGLCubeRenderTarget===!0,it=ht.length>1;if(!it){if(K.__webglTexture===void 0)K.__webglTexture=t.createTexture();K.__version=x.version,a.memory.textures++}if(ft){q.__webglFramebuffer=[];for(let tt=0;tt<6;tt++)if(x.mipmaps.length>0){q.__webglFramebuffer[tt]=[];for(let at=0;at<x.mipmaps.length;at++)q.__webglFramebuffer[tt][at]=t.createFramebuffer()}else q.__webglFramebuffer[tt]=t.createFramebuffer()}else{if(x.mipmaps.length>0){q.__webglFramebuffer=[];for(let tt=0;tt<x.mipmaps.length;tt++)q.__webglFramebuffer[tt]=t.createFramebuffer()}else q.__webglFramebuffer=t.createFramebuffer();if(it)for(let tt=0,at=ht.length;tt<at;tt++){let yt=i.get(ht[tt]);if(yt.__webglTexture===void 0)yt.__webglTexture=t.createTexture(),a.memory.textures++}if(E.samples>0&&Ce(E)===!1){q.__webglMultisampledFramebuffer=t.createFramebuffer(),q.__webglColorRenderbuffer=[],n.bindFramebuffer(t.FRAMEBUFFER,q.__webglMultisampledFramebuffer);for(let tt=0;tt<ht.length;tt++){let at=ht[tt];q.__webglColorRenderbuffer[tt]=t.createRenderbuffer(),t.bindRenderbuffer(t.RENDERBUFFER,q.__webglColorRenderbuffer[tt]);let yt=r.convert(at.format,at.colorSpace),L=r.convert(at.type),lt=D(at.internalFormat,yt,L,at.normalized,at.colorSpace,E.isXRRenderTarget===!0),st=At(E);t.renderbufferStorageMultisample(t.RENDERBUFFER,st,lt,E.width,E.height),t.framebufferRenderbuffer(t.FRAMEBUFFER,t.COLOR_ATTACHMENT0+tt,t.RENDERBUFFER,q.__webglColorRenderbuffer[tt])}if(t.bindRenderbuffer(t.RENDERBUFFER,null),E.depthBuffer)q.__webglDepthRenderbuffer=t.createRenderbuffer(),Ot(q.__webglDepthRenderbuffer,E,!0);n.bindFramebuffer(t.FRAMEBUFFER,null)}}if(ft){n.bindTexture(t.TEXTURE_CUBE_MAP,K.__webglTexture),de(t.TEXTURE_CUBE_MAP,x);for(let tt=0;tt<6;tt++)if(x.mipmaps.length>0)for(let at=0;at<x.mipmaps.length;at++)Vt(q.__webglFramebuffer[tt][at],E,x,t.COLOR_ATTACHMENT0,t.TEXTURE_CUBE_MAP_POSITIVE_X+tt,at);else Vt(q.__webglFramebuffer[tt],E,x,t.COLOR_ATTACHMENT0,t.TEXTURE_CUBE_MAP_POSITIVE_X+tt,0);if(w(x))b(t.TEXTURE_CUBE_MAP);else if(x.mipmaps.length>0)t.texParameteri(t.TEXTURE_CUBE_MAP,t.TEXTURE_MAX_LEVEL,x.mipmaps.length-1);n.unbindTexture()}else if(it){for(let tt=0,at=ht.length;tt<at;tt++){let yt=ht[tt],L=i.get(yt),lt=t.TEXTURE_2D;if(E.isWebGL3DRenderTarget||E.isWebGLArrayRenderTarget)lt=E.isWebGL3DRenderTarget?t.TEXTURE_3D:t.TEXTURE_2D_ARRAY;if(n.bindTexture(lt,L.__webglTexture),de(lt,yt),Vt(q.__webglFramebuffer,E,yt,t.COLOR_ATTACHMENT0+tt,lt,0),w(yt))b(lt)}n.unbindTexture()}else{let tt=t.TEXTURE_2D;if(E.isWebGL3DRenderTarget||E.isWebGLArrayRenderTarget)tt=E.isWebGL3DRenderTarget?t.TEXTURE_3D:t.TEXTURE_2D_ARRAY;if(n.bindTexture(tt,K.__webglTexture),de(tt,x),x.mipmaps.length>0)for(let at=0;at<x.mipmaps.length;at++)Vt(q.__webglFramebuffer[at],E,x,t.COLOR_ATTACHMENT0,tt,at);else Vt(q.__webglFramebuffer,E,x,t.COLOR_ATTACHMENT0,tt,0);if(w(x))b(tt);else if(x.mipmaps.length>0)t.texParameteri(tt,t.TEXTURE_MAX_LEVEL,x.mipmaps.length-1);n.unbindTexture()}if(E.depthBuffer)he(E)}function $e(E){let x=E.textures;for(let q=0,K=x.length;q<K;q++){let ht=x[q];if(w(ht)&&ht.mipmapsAutoUpdate===!0){let ft=C(E),it=i.get(ht).__webglTexture;n.bindTexture(ft,it),b(ft),n.unbindTexture()}}}let se=[];function He(E){if(E.samples>0){if(Ce(E)===!1){let{textures:x,width:q,height:K}=E,ht=t.COLOR_BUFFER_BIT,ft=E.stencilBuffer?t.DEPTH_STENCIL_ATTACHMENT:t.DEPTH_ATTACHMENT,it=i.get(E),tt=x.length>1;if(tt)for(let yt=0;yt<x.length;yt++)n.bindFramebuffer(t.FRAMEBUFFER,it.__webglMultisampledFramebuffer),t.framebufferRenderbuffer(t.FRAMEBUFFER,t.COLOR_ATTACHMENT0+yt,t.RENDERBUFFER,null),n.bindFramebuffer(t.FRAMEBUFFER,it.__webglFramebuffer),t.framebufferTexture2D(t.DRAW_FRAMEBUFFER,t.COLOR_ATTACHMENT0+yt,t.TEXTURE_2D,null,0);if(n.bindFramebuffer(t.READ_FRAMEBUFFER,it.__webglMultisampledFramebuffer),E.texture.mipmaps.length>0)n.bindFramebuffer(t.DRAW_FRAMEBUFFER,it.__webglFramebuffer[0]);else n.bindFramebuffer(t.DRAW_FRAMEBUFFER,it.__webglFramebuffer);for(let yt=0;yt<x.length;yt++){if(E.resolveDepthBuffer){if(E.depthBuffer)ht|=t.DEPTH_BUFFER_BIT;if(E.stencilBuffer&&E.resolveStencilBuffer)ht|=t.STENCIL_BUFFER_BIT}if(tt){t.framebufferRenderbuffer(t.READ_FRAMEBUFFER,t.COLOR_ATTACHMENT0,t.RENDERBUFFER,it.__webglColorRenderbuffer[yt]);let L=i.get(x[yt]).__webglTexture;t.framebufferTexture2D(t.DRAW_FRAMEBUFFER,t.COLOR_ATTACHMENT0,t.TEXTURE_2D,L,0)}if(t.blitFramebuffer(0,0,q,K,0,0,q,K,ht,t.NEAREST),l===!0){if(se.length=0,se.push(t.COLOR_ATTACHMENT0+yt),E.depthBuffer&&E.storeMultisampledDepthBuffer===!1)se.push(ft);t.invalidateFramebuffer(t.READ_FRAMEBUFFER,se)}}if(n.bindFramebuffer(t.READ_FRAMEBUFFER,null),n.bindFramebuffer(t.DRAW_FRAMEBUFFER,null),tt)for(let yt=0;yt<x.length;yt++){n.bindFramebuffer(t.FRAMEBUFFER,it.__webglMultisampledFramebuffer),t.framebufferRenderbuffer(t.FRAMEBUFFER,t.COLOR_ATTACHMENT0+yt,t.RENDERBUFFER,it.__webglColorRenderbuffer[yt]);let L=i.get(x[yt]).__webglTexture;n.bindFramebuffer(t.FRAMEBUFFER,it.__webglFramebuffer),t.framebufferTexture2D(t.DRAW_FRAMEBUFFER,t.COLOR_ATTACHMENT0+yt,t.TEXTURE_2D,L,0)}n.bindFramebuffer(t.DRAW_FRAMEBUFFER,it.__webglMultisampledFramebuffer)}else if(E.depthBuffer&&E.storeMultisampledDepthBuffer===!1&&l){let x=E.stencilBuffer?t.DEPTH_STENCIL_ATTACHMENT:t.DEPTH_ATTACHMENT;t.invalidateFramebuffer(t.DRAW_FRAMEBUFFER,[x])}}}function At(E){return Math.min(s.maxSamples,E.samples)}function Ce(E){let x=i.get(E);return E.samples>0&&e.has("WEBGL_multisampled_render_to_texture")===!0&&x.__useRenderToTexture!==!1}function Jt(E){let x=a.render.frame;if(u.get(E)!==x)u.set(E,x),E.update()}function ne(E,x){let{colorSpace:q,format:K,type:ht}=E;if(E.isCompressedTexture===!0||E.isVideoTexture===!0)return x;if(q!==ec&&q!==os)if(Se.getTransfer(q)===Fe){if(K!==Ri||ht!==ii)te("WebGLTextures: sRGB encoded textures have to use RGBAFormat and UnsignedByteType.")}else ee("WebGLTextures: Unsupported texture color space:",q);return x}function Ve(E){if(typeof HTMLImageElement<"u"&&E instanceof HTMLImageElement)c.width=E.naturalWidth||E.width,c.height=E.naturalHeight||E.height;else if(typeof VideoFrame<"u"&&E instanceof VideoFrame)c.width=E.displayWidth,c.height=E.displayHeight;else c.width=E.width,c.height=E.height;return c}this.allocateTextureUnit=ct,this.resetTextureUnits=ot,this.getTextureUnits=pt,this.setTextureUnits=Ft,this.setTexture2D=Bt,this.setTexture2DArray=$t,this.setTexture3D=Yt,this.setTextureCube=Ut,this.rebindTextures=Ae,this.setupRenderTarget=O,this.updateRenderTargetMipmap=$e,this.updateMultisampleRenderTarget=He,this.setupDepthRenderbuffer=he,this.setupFrameBufferTexture=Vt,this.useMultisampledRTT=Ce,this.dispose=Y}function Gx(t,e){function n(i,s=os){let r,a=Se.getTransfer(s);if(i===ii)return t.UNSIGNED_BYTE;if(i===vl)return t.UNSIGNED_SHORT_4_4_4_4;if(i===yl)return t.UNSIGNED_SHORT_5_5_5_1;if(i===Bu)return t.UNSIGNED_INT_5_9_9_9_REV;if(i===zu)return t.UNSIGNED_INT_10F_11F_11F_REV;if(i===Fu)return t.BYTE;if(i===Ou)return t.SHORT;if(i===Er)return t.UNSIGNED_SHORT;if(i===xl)return t.INT;if(i===Hi)return t.UNSIGNED_INT;if(i===Ai)return t.FLOAT;if(i===qn)return t.HALF_FLOAT;if(i===ku)return t.ALPHA;if(i===Gu)return t.RGB;if(i===Ri)return t.RGBA;if(i===Xs)return t.DEPTH_COMPONENT;if(i===Vi)return t.DEPTH_STENCIL;if(i===Hu)return t.RED;if(i===Ml)return t.RED_INTEGER;if(i===as)return t.RG;if(i===Sl)return t.RG_INTEGER;if(i===bl)return t.RGBA_INTEGER;if(i===Da||i===Ua||i===Fa||i===Oa)if(a===Fe)if(r=e.get("WEBGL_compressed_texture_s3tc_srgb"),r!==null){if(i===Da)return r.COMPRESSED_SRGB_S3TC_DXT1_EXT;if(i===Ua)return r.COMPRESSED_SRGB_ALPHA_S3TC_DXT1_EXT;if(i===Fa)return r.COMPRESSED_SRGB_ALPHA_S3TC_DXT3_EXT;if(i===Oa)return r.COMPRESSED_SRGB_ALPHA_S3TC_DXT5_EXT}else return null;else if(r=e.get("WEBGL_compressed_texture_s3tc"),r!==null){if(i===Da)return r.COMPRESSED_RGB_S3TC_DXT1_EXT;if(i===Ua)return r.COMPRESSED_RGBA_S3TC_DXT1_EXT;if(i===Fa)return r.COMPRESSED_RGBA_S3TC_DXT3_EXT;if(i===Oa)return r.COMPRESSED_RGBA_S3TC_DXT5_EXT}else return null;if(i===El||i===Tl||i===wl||i===Al)if(r=e.get("WEBGL_compressed_texture_pvrtc"),r!==null){if(i===El)return r.COMPRESSED_RGB_PVRTC_4BPPV1_IMG;if(i===Tl)return r.COMPRESSED_RGB_PVRTC_2BPPV1_IMG;if(i===wl)return r.COMPRESSED_RGBA_PVRTC_4BPPV1_IMG;if(i===Al)return r.COMPRESSED_RGBA_PVRTC_2BPPV1_IMG}else return null;if(i===Rl||i===Cl||i===Il||i===Pl||i===Ll||i===Ba||i===Nl)if(r=e.get("WEBGL_compressed_texture_etc"),r!==null){if(i===Rl||i===Cl)return a===Fe?r.COMPRESSED_SRGB8_ETC2:r.COMPRESSED_RGB8_ETC2;if(i===Il)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ETC2_EAC:r.COMPRESSED_RGBA8_ETC2_EAC;if(i===Pl)return r.COMPRESSED_R11_EAC;if(i===Ll)return r.COMPRESSED_SIGNED_R11_EAC;if(i===Ba)return r.COMPRESSED_RG11_EAC;if(i===Nl)return r.COMPRESSED_SIGNED_RG11_EAC}else return null;if(i===Dl||i===Ul||i===Fl||i===Ol||i===Bl||i===zl||i===kl||i===Gl||i===Hl||i===Vl||i===Wl||i===Xl||i===ql||i===Yl)if(r=e.get("WEBGL_compressed_texture_astc"),r!==null){if(i===Dl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_4x4_KHR:r.COMPRESSED_RGBA_ASTC_4x4_KHR;if(i===Ul)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_5x4_KHR:r.COMPRESSED_RGBA_ASTC_5x4_KHR;if(i===Fl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_5x5_KHR:r.COMPRESSED_RGBA_ASTC_5x5_KHR;if(i===Ol)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_6x5_KHR:r.COMPRESSED_RGBA_ASTC_6x5_KHR;if(i===Bl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_6x6_KHR:r.COMPRESSED_RGBA_ASTC_6x6_KHR;if(i===zl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_8x5_KHR:r.COMPRESSED_RGBA_ASTC_8x5_KHR;if(i===kl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_8x6_KHR:r.COMPRESSED_RGBA_ASTC_8x6_KHR;if(i===Gl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_8x8_KHR:r.COMPRESSED_RGBA_ASTC_8x8_KHR;if(i===Hl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_10x5_KHR:r.COMPRESSED_RGBA_ASTC_10x5_KHR;if(i===Vl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_10x6_KHR:r.COMPRESSED_RGBA_ASTC_10x6_KHR;if(i===Wl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_10x8_KHR:r.COMPRESSED_RGBA_ASTC_10x8_KHR;if(i===Xl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_10x10_KHR:r.COMPRESSED_RGBA_ASTC_10x10_KHR;if(i===ql)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_12x10_KHR:r.COMPRESSED_RGBA_ASTC_12x10_KHR;if(i===Yl)return a===Fe?r.COMPRESSED_SRGB8_ALPHA8_ASTC_12x12_KHR:r.COMPRESSED_RGBA_ASTC_12x12_KHR}else return null;if(i===Zl||i===Jl||i===$l)if(r=e.get("EXT_texture_compression_bptc"),r!==null){if(i===Zl)return a===Fe?r.COMPRESSED_SRGB_ALPHA_BPTC_UNORM_EXT:r.COMPRESSED_RGBA_BPTC_UNORM_EXT;if(i===Jl)return r.COMPRESSED_RGB_BPTC_SIGNED_FLOAT_EXT;if(i===$l)return r.COMPRESSED_RGB_BPTC_UNSIGNED_FLOAT_EXT}else return null;if(i===Kl||i===Ql||i===za||i===jl)if(r=e.get("EXT_texture_compression_rgtc"),r!==null){if(i===Kl)return r.COMPRESSED_RED_RGTC1_EXT;if(i===Ql)return r.COMPRESSED_SIGNED_RED_RGTC1_EXT;if(i===za)return r.COMPRESSED_RED_GREEN_RGTC2_EXT;if(i===jl)return r.COMPRESSED_SIGNED_RED_GREEN_RGTC2_EXT}else return null;if(i===rs)return t.UNSIGNED_INT_24_8;return t[i]!==void 0?t[i]:null}return{convert:n}}var Hx=`
void main() {

	gl_Position = vec4( position, 1.0 );

}`,Vx=`
uniform sampler2DArray depthColor;
uniform float depthWidth;
uniform float depthHeight;

void main() {

	vec2 coord = vec2( gl_FragCoord.x / depthWidth, gl_FragCoord.y / depthHeight );

	if ( coord.x >= 1.0 ) {

		gl_FragDepth = texture( depthColor, vec3( coord.x - 1.0, coord.y, 1 ) ).r;

	} else {

		gl_FragDepth = texture( depthColor, vec3( coord.x, coord.y, 0 ) ).r;

	}

}`;class Zd{constructor(){this.texture=null,this.mesh=null,this.depthNear=0,this.depthFar=0}init(t,e){if(this.texture===null){let n=new Za(t.texture);if(t.depthNear!==e.depthNear||t.depthFar!==e.depthFar)this.depthNear=t.depthNear,this.depthFar=t.depthFar;this.texture=n}}getMesh(t){if(this.texture!==null){if(this.mesh===null){let e=t.cameras[0].viewport,n=new si({vertexShader:Hx,fragmentShader:Vx,uniforms:{depthColor:{value:this.texture},depthWidth:{value:e.z},depthHeight:{value:e.w}}});this.mesh=new Ze(new us(20,20),n)}}return this.mesh}reset(){this.texture=null,this.mesh=null}getDepthTexture(){return this.texture}}class Jd extends Ci{constructor(t,e){super();let n=this,i=null,s=1,r=null,a="local-floor",o=1,l=null,c=null,u=null,d=null,h=null,f=null,g=typeof XRWebGLBinding<"u",S=new Zd,p={},m=e.getContextAttributes(),T=null,w=null,b=[],C=[],D=new bt,_=null,M=null,P=new Mn;P.viewport=new Ye;let V=new Mn;V.viewport=new Ye;let N=[P,V],W=new Fc,rt=null,I=null;this.cameraAutoUpdate=!0,this.enabled=!1,this.isPresenting=!1,this.getController=function(ct){let mt=b[ct];if(mt===void 0)mt=new Ar,b[ct]=mt;return mt.getTargetRaySpace()},this.getControllerGrip=function(ct){let mt=b[ct];if(mt===void 0)mt=new Ar,b[ct]=mt;return mt.getGripSpace()},this.getHand=function(ct){let mt=b[ct];if(mt===void 0)mt=new Ar,b[ct]=mt;return mt.getHandSpace()};function Y(ct){let mt=C.indexOf(ct.inputSource);if(mt===-1)return;let Bt=b[mt];if(Bt!==void 0)Bt.update(ct.inputSource,ct.frame,l||r),Bt.dispatchEvent({type:ct.type,data:ct.inputSource})}function j(){i.removeEventListener("select",Y),i.removeEventListener("selectstart",Y),i.removeEventListener("selectend",Y),i.removeEventListener("squeeze",Y),i.removeEventListener("squeezestart",Y),i.removeEventListener("squeezeend",Y),i.removeEventListener("end",j),i.removeEventListener("inputsourceschange",k);for(let ct=0;ct<b.length;ct++){let mt=C[ct];if(mt===null)continue;C[ct]=null,b[ct].disconnect(mt)}rt=null,I=null,S.reset();for(let ct in p)delete p[ct];if(t.setRenderTarget(T),h=null,d=null,u=null,i=null,w=null,Ft.stop(),n.isPresenting=!1,t.setPixelRatio(_),t.setSize(D.width,D.height,!1),M!==null){let ct=M.camera;ct.fov=M.fov,ct.zoom=M.zoom,ct.updateProjectionMatrix(),M=null}n.dispatchEvent({type:"sessionend"})}this.setFramebufferScaleFactor=function(ct){if(s=ct,n.isPresenting===!0)te("WebXRManager: Cannot change framebuffer scale while presenting.")},this.setReferenceSpaceType=function(ct){if(a=ct,n.isPresenting===!0)te("WebXRManager: Cannot change reference space type while presenting.")},this.getReferenceSpace=function(){return l||r},this.setReferenceSpace=function(ct){l=ct},this.getBaseLayer=function(){return d!==null?d:h},this.getBinding=function(){if(u===null&&g)u=new XRWebGLBinding(i,e);return u},this.getFrame=function(){return f},this.getSession=function(){return i},this.setSession=async function(ct){if(i=ct,i!==null){if(T=t.getRenderTarget(),i.addEventListener("select",Y),i.addEventListener("selectstart",Y),i.addEventListener("selectend",Y),i.addEventListener("squeeze",Y),i.addEventListener("squeezestart",Y),i.addEventListener("squeezeend",Y),i.addEventListener("end",j),i.addEventListener("inputsourceschange",k),m.xrCompatible!==!0)await e.makeXRCompatible();if(_=t.getPixelRatio(),t.getSize(D),!(g&&("createProjectionLayer"in XRWebGLBinding.prototype))){let Bt={antialias:m.antialias,alpha:!0,depth:m.depth,stencil:m.stencil,framebufferScaleFactor:s};h=new XRWebGLLayer(i,e,Bt),i.updateRenderState({baseLayer:h}),t.setPixelRatio(1),t.setSize(h.framebufferWidth,h.framebufferHeight,!1),w=new Rn(h.framebufferWidth,h.framebufferHeight,{format:Ri,type:ii,colorSpace:t.outputColorSpace,stencilBuffer:m.stencil,resolveDepthBuffer:h.ignoreDepthValues===!1,resolveStencilBuffer:h.ignoreDepthValues===!1,storeMultisampledDepthBuffer:h.ignoreDepthValues===!1,storeMultisampledStencilBuffer:h.ignoreDepthValues===!1})}else{let Bt=null,$t=null,Yt=null;if(m.depth)Yt=m.stencil?e.DEPTH24_STENCIL8:e.DEPTH_COMPONENT24,Bt=m.stencil?Vi:Xs,$t=m.stencil?rs:Hi;let Ut={colorFormat:e.RGBA8,depthFormat:Yt,scaleFactor:s};u=this.getBinding(),d=u.createProjectionLayer(Ut),i.updateRenderState({layers:[d]}),t.setPixelRatio(1),t.setSize(d.textureWidth,d.textureHeight,!1),w=new Rn(d.textureWidth,d.textureHeight,{format:Ri,type:ii,depthTexture:new Xi(d.textureWidth,d.textureHeight,$t,void 0,void 0,void 0,void 0,void 0,void 0,Bt),stencilBuffer:m.stencil,colorSpace:t.outputColorSpace,samples:m.antialias?4:0,resolveDepthBuffer:d.ignoreDepthValues===!1,resolveStencilBuffer:d.ignoreDepthValues===!1,storeMultisampledDepthBuffer:d.ignoreDepthValues===!1,storeMultisampledStencilBuffer:d.ignoreDepthValues===!1})}w.isXRRenderTarget=!0,this.setFoveation(o),l=null,r=await i.requestReferenceSpace(a),Ft.setContext(i),Ft.start(),n.isPresenting=!0,n.dispatchEvent({type:"sessionstart"})}},this.getEnvironmentBlendMode=function(){if(i!==null)return i.environmentBlendMode},this.getDepthTexture=function(){return S.getDepthTexture()};function k(ct){for(let mt=0;mt<ct.removed.length;mt++){let Bt=ct.removed[mt],$t=C.indexOf(Bt);if($t>=0)C[$t]=null,b[$t].disconnect(Bt)}for(let mt=0;mt<ct.added.length;mt++){let Bt=ct.added[mt],$t=C.indexOf(Bt);if($t===-1){for(let Ut=0;Ut<b.length;Ut++)if(Ut>=C.length){C.push(Bt),$t=Ut;break}else if(C[Ut]===null){C[Ut]=Bt,$t=Ut;break}if($t===-1)break}let Yt=b[$t];if(Yt)Yt.connect(Bt)}}function J(ct,mt){if(mt===null)ct.matrixWorld.copy(ct.matrix);else ct.matrixWorld.multiplyMatrices(mt.matrixWorld,ct.matrix);ct.matrixWorldInverse.copy(ct.matrixWorld).invert()}this.updateCamera=function(ct){if(i===null)return;let{near:mt,far:Bt}=ct;if(S.texture!==null){if(S.depthNear>0)mt=S.depthNear;if(S.depthFar>0)Bt=S.depthFar}if(W.near=V.near=P.near=mt,W.far=V.far=P.far=Bt,rt!==W.near||I!==W.far)i.updateRenderState({depthNear:W.near,depthFar:W.far}),rt=W.near,I=W.far;W.layers.mask=ct.layers.mask|6,P.layers.mask=W.layers.mask&-5,V.layers.mask=W.layers.mask&-3;let $t=ct.parent,Yt=W.cameras;J(W,$t);for(let Ut=0;Ut<Yt.length;Ut++)J(Yt[Ut],$t);if(W.projectionMatrix.copy(P.projectionMatrix),W.projectionMatrixInverse.copy(P.projectionMatrixInverse),M===null&&ct.isPerspectiveCamera)M={camera:ct,fov:ct.fov,zoom:ct.zoom};nt(ct,W,$t)};function nt(ct,mt,Bt){if(Bt===null)ct.matrix.copy(mt.matrixWorld);else ct.matrix.copy(Bt.matrixWorld),ct.matrix.invert(),ct.matrix.multiply(mt.matrixWorld);if(ct.matrix.decompose(ct.position,ct.quaternion,ct.scale),ct.updateMatrixWorld(!0),ct.projectionMatrix.copy(mt.projectionMatrix),ct.projectionMatrixInverse.copy(mt.projectionMatrixInverse),ct.isPerspectiveCamera)ct.fov=Ta*2*Math.atan(1/ct.projectionMatrix.elements[5]),ct.zoom=1}this.getCamera=function(){return W},this.getFoveation=function(){if(d===null&&h===null)return;return o},this.setFoveation=function(ct){if(o=ct,d!==null)d.fixedFoveation=ct;if(h!==null&&h.fixedFoveation!==void 0)h.fixedFoveation=ct},this.hasDepthSensing=function(){return S.texture!==null},this.getDepthSensingMesh=function(){return S.getMesh(W)},this.getCameraTexture=function(ct){return p[ct]};let ot=null;function pt(ct,mt){if(c=mt.getViewerPose(l||r),f=mt,c!==null){let Bt=c.views;if(h!==null)t.setRenderTargetFramebuffer(w,h.framebuffer),t.setRenderTarget(w);let $t=!1;if(Bt.length!==W.cameras.length)W.cameras.length=0,$t=!0;for(let le=0;le<Bt.length;le++){let Kt=Bt[le],de=null;if(h!==null)de=h.getViewport(Kt);else{let vt=u.getViewSubImage(d,Kt);if(de=vt.viewport,le===0)t.setRenderTargetTextures(w,vt.colorTexture,vt.depthStencilTexture),t.setRenderTarget(w)}let dt=N[le];if(dt===void 0)dt=new Mn,dt.layers.enable(le),dt.viewport=new Ye,N[le]=dt;if(dt.matrix.fromArray(Kt.transform.matrix),dt.matrix.decompose(dt.position,dt.quaternion,dt.scale),dt.projectionMatrix.fromArray(Kt.projectionMatrix),dt.projectionMatrixInverse.copy(dt.projectionMatrix).invert(),dt.viewport.set(de.x,de.y,de.width,de.height),le===0)W.matrix.copy(dt.matrix),W.matrix.decompose(W.position,W.quaternion,W.scale);if($t===!0)W.cameras.push(dt)}let Yt=i.enabledFeatures;if(Yt&&Yt.includes("depth-sensing")&&i.depthUsage=="gpu-optimized"&&g){u=n.getBinding();let le=u.getDepthInformation(Bt[0]);if(le&&le.isValid&&le.texture)S.init(le,i.renderState)}if(Yt&&Yt.includes("camera-access")&&g){t.state.unbindTexture(),u=n.getBinding();for(let le=0;le<Bt.length;le++){let Kt=Bt[le].camera;if(Kt){let de=p[Kt];if(!de)de=new Za,p[Kt]=de;let dt=u.getCameraImage(Kt);de.sourceTexture=dt}}}}for(let Bt=0;Bt<b.length;Bt++){let $t=C[Bt],Yt=b[Bt];if($t!==null&&Yt!==void 0)Yt.update($t,mt,l||r)}if(ot)ot(ct,mt);if(mt.detectedPlanes)n.dispatchEvent({type:"planesdetected",data:mt});f=null}let Ft=new Nd;Ft.setAnimationLoop(pt),this.setAnimationLoop=function(ct){ot=ct},this.dispose=function(){}}}var Wx=new Re,$d=new oe;$d.set(-1,0,0,0,1,0,0,0,1);function Xx(t,e){function n(p,m){if(p.matrixAutoUpdate===!0)p.updateMatrix();m.value.copy(p.matrix)}function i(p,m){if(m.color.getRGB(p.fogColor.value,yc(t)),m.isFog)p.fogNear.value=m.near,p.fogFar.value=m.far;else if(m.isFogExp2)p.fogDensity.value=m.density}function s(p,m,T,w,b){if(m.isNodeMaterial)m.uniformsNeedUpdate=!1;else if(m.isMeshBasicMaterial)r(p,m);else if(m.isMeshLambertMaterial){if(r(p,m),m.envMap)p.envMapIntensity.value=m.envMapIntensity}else if(m.isMeshToonMaterial)r(p,m),d(p,m);else if(m.isMeshPhongMaterial){if(r(p,m),u(p,m),m.envMap)p.envMapIntensity.value=m.envMapIntensity}else if(m.isMeshStandardMaterial){if(r(p,m),h(p,m),m.isMeshPhysicalMaterial)f(p,m,b)}else if(m.isMeshMatcapMaterial)r(p,m),g(p,m);else if(m.isMeshDepthMaterial)r(p,m);else if(m.isMeshDistanceMaterial)r(p,m),S(p,m);else if(m.isMeshNormalMaterial)r(p,m);else if(m.isLineBasicMaterial){if(a(p,m),m.isLineDashedMaterial)o(p,m)}else if(m.isPointsMaterial)l(p,m,T,w);else if(m.isSpriteMaterial)c(p,m);else if(m.isShadowMaterial)p.color.value.copy(m.color),p.opacity.value=m.opacity;else if(m.isShaderMaterial)m.uniformsNeedUpdate=!1}function r(p,m){if(p.opacity.value=m.opacity,m.color)p.diffuse.value.copy(m.color);if(m.emissive)p.emissive.value.copy(m.emissive).multiplyScalar(m.emissiveIntensity);if(m.map)p.map.value=m.map,n(m.map,p.mapTransform);if(m.alphaMap)p.alphaMap.value=m.alphaMap,n(m.alphaMap,p.alphaMapTransform);if(m.bumpMap){if(p.bumpMap.value=m.bumpMap,n(m.bumpMap,p.bumpMapTransform),p.bumpScale.value=m.bumpScale,m.side===xn)p.bumpScale.value*=-1}if(m.normalMap){if(p.normalMap.value=m.normalMap,n(m.normalMap,p.normalMapTransform),p.normalScale.value.copy(m.normalScale),m.side===xn)p.normalScale.value.negate()}if(m.displacementMap)p.displacementMap.value=m.displacementMap,n(m.displacementMap,p.displacementMapTransform),p.displacementScale.value=m.displacementScale,p.displacementBias.value=m.displacementBias;if(m.emissiveMap)p.emissiveMap.value=m.emissiveMap,n(m.emissiveMap,p.emissiveMapTransform);if(m.specularMap)p.specularMap.value=m.specularMap,n(m.specularMap,p.specularMapTransform);if(m.alphaTest>0)p.alphaTest.value=m.alphaTest;let T=e.get(m),{envMap:w,envMapRotation:b}=T;if(w){if(p.envMap.value=w,p.envMapRotation.value.setFromMatrix4(Wx.makeRotationFromEuler(b)).transpose(),w.isCubeTexture&&w.isRenderTargetTexture===!1)p.envMapRotation.value.premultiply($d);p.reflectivity.value=m.reflectivity,p.ior.value=m.ior,p.refractionRatio.value=m.refractionRatio}if(m.lightMap)p.lightMap.value=m.lightMap,p.lightMapIntensity.value=m.lightMapIntensity,n(m.lightMap,p.lightMapTransform);if(m.aoMap)p.aoMap.value=m.aoMap,p.aoMapIntensity.value=m.aoMapIntensity,n(m.aoMap,p.aoMapTransform)}function a(p,m){if(p.diffuse.value.copy(m.color),p.opacity.value=m.opacity,m.map)p.map.value=m.map,n(m.map,p.mapTransform)}function o(p,m){p.dashSize.value=m.dashSize,p.totalSize.value=m.dashSize+m.gapSize,p.scale.value=m.scale}function l(p,m,T,w){if(p.diffuse.value.copy(m.color),p.opacity.value=m.opacity,p.size.value=m.size*T,p.scale.value=w*.5,m.map)p.map.value=m.map,n(m.map,p.uvTransform);if(m.alphaMap)p.alphaMap.value=m.alphaMap,n(m.alphaMap,p.alphaMapTransform);if(m.alphaTest>0)p.alphaTest.value=m.alphaTest}function c(p,m){if(p.diffuse.value.copy(m.color),p.opacity.value=m.opacity,p.rotation.value=m.rotation,m.map)p.map.value=m.map,n(m.map,p.mapTransform);if(m.alphaMap)p.alphaMap.value=m.alphaMap,n(m.alphaMap,p.alphaMapTransform);if(m.alphaTest>0)p.alphaTest.value=m.alphaTest}function u(p,m){p.specular.value.copy(m.specular),p.shininess.value=Math.max(m.shininess,1e-4)}function d(p,m){if(m.gradientMap)p.gradientMap.value=m.gradientMap}function h(p,m){if(p.metalness.value=m.metalness,m.metalnessMap)p.metalnessMap.value=m.metalnessMap,n(m.metalnessMap,p.metalnessMapTransform);if(p.roughness.value=m.roughness,m.roughnessMap)p.roughnessMap.value=m.roughnessMap,n(m.roughnessMap,p.roughnessMapTransform);if(m.envMap)p.envMapIntensity.value=m.envMapIntensity}function f(p,m,T){if(p.ior.value=m.ior,m.diffuseRoughness>0){if(p.diffuseRoughness.value=m.diffuseRoughness,m.diffuseRoughnessMap)p.diffuseRoughnessMap.value=m.diffuseRoughnessMap,n(m.diffuseRoughnessMap,p.diffuseRoughnessMapTransform)}if(m.sheen>0){if(p.sheenColor.value.copy(m.sheenColor).multiplyScalar(m.sheen),p.sheenRoughness.value=m.sheenRoughness,m.sheenColorMap)p.sheenColorMap.value=m.sheenColorMap,n(m.sheenColorMap,p.sheenColorMapTransform);if(m.sheenRoughnessMap)p.sheenRoughnessMap.value=m.sheenRoughnessMap,n(m.sheenRoughnessMap,p.sheenRoughnessMapTransform)}if(m.clearcoat>0){if(p.clearcoat.value=m.clearcoat,p.clearcoatRoughness.value=m.clearcoatRoughness,m.clearcoatMap)p.clearcoatMap.value=m.clearcoatMap,n(m.clearcoatMap,p.clearcoatMapTransform);if(m.clearcoatRoughnessMap)p.clearcoatRoughnessMap.value=m.clearcoatRoughnessMap,n(m.clearcoatRoughnessMap,p.clearcoatRoughnessMapTransform);if(m.clearcoatNormalMap){if(p.clearcoatNormalMap.value=m.clearcoatNormalMap,n(m.clearcoatNormalMap,p.clearcoatNormalMapTransform),p.clearcoatNormalScale.value.copy(m.clearcoatNormalScale),m.side===xn)p.clearcoatNormalScale.value.negate()}}if(m.dispersion>0)p.dispersion.value=m.dispersion;if(m.retroreflectivity>0)p.retroreflectivity.value=m.retroreflectivity;if(m.iridescence>0){if(p.iridescence.value=m.iridescence,p.iridescenceIOR.value=m.iridescenceIOR,p.iridescenceThicknessMinimum.value=m.iridescenceThicknessMinimum,p.iridescenceThicknessMaximum.value=m.iridescenceThicknessMaximum,m.iridescenceMap)p.iridescenceMap.value=m.iridescenceMap,n(m.iridescenceMap,p.iridescenceMapTransform);if(m.iridescenceThicknessMap)p.iridescenceThicknessMap.value=m.iridescenceThicknessMap,n(m.iridescenceThicknessMap,p.iridescenceThicknessMapTransform)}if(m.transmission>0){if(p.transmission.value=m.transmission,p.transmissionSamplerMap.value=T.texture,p.transmissionSamplerSize.value.set(T.width,T.height),m.transmissionMap)p.transmissionMap.value=m.transmissionMap,n(m.transmissionMap,p.transmissionMapTransform);if(p.thickness.value=m.thickness,m.thicknessMap)p.thicknessMap.value=m.thicknessMap,n(m.thicknessMap,p.thicknessMapTransform);p.attenuationDistance.value=m.attenuationDistance,p.attenuationColor.value.copy(m.attenuationColor)}if(m.anisotropy>0){if(p.anisotropyVector.value.set(m.anisotropy*Math.cos(m.anisotropyRotation),m.anisotropy*Math.sin(m.anisotropyRotation)),m.anisotropyMap)p.anisotropyMap.value=m.anisotropyMap,n(m.anisotropyMap,p.anisotropyMapTransform)}if(p.specularIntensity.value=m.specularIntensity,p.specularColor.value.copy(m.specularColor),m.specularColorMap)p.specularColorMap.value=m.specularColorMap,n(m.specularColorMap,p.specularColorMapTransform);if(m.specularIntensityMap)p.specularIntensityMap.value=m.specularIntensityMap,n(m.specularIntensityMap,p.specularIntensityMapTransform)}function g(p,m){if(m.matcap)p.matcap.value=m.matcap}function S(p,m){let T=e.get(m).light;p.referencePosition.value.setFromMatrixPosition(T.matrixWorld),p.nearDistance.value=T.shadow.camera.near,p.farDistance.value=T.shadow.camera.far}return{refreshFogUniforms:i,refreshMaterialUniforms:s}}function qx(t,e,n,i){let s={},r={};function a(T,w){let b=w.program;i.uniformBlockBinding(T,b,s[T.id])}function o(T,w){let b=s[T.id];if(b===void 0)g(T),b=l(T),s[T.id]=b,T.addEventListener("dispose",p);let C=w.program;i.updateUBOMapping(T,C);let D=e.render.frame;if(r[T.id]!==D)c(T),r[T.id]=D}function l(T){let w=t.createBuffer(),{__size:b,usage:C}=T;return t.bindBuffer(t.UNIFORM_BUFFER,w),t.bufferData(t.UNIFORM_BUFFER,b,C),t.bindBuffer(t.UNIFORM_BUFFER,null),w}function c(T){let w=s[T.id],{uniforms:b,__cache:C}=T;t.bindBuffer(t.UNIFORM_BUFFER,w);for(let D=0,_=b.length;D<_;D++){let M=b[D];if(Array.isArray(M))for(let P=0,V=M.length;P<V;P++)u(M[P],D,P,C);else u(M,D,0,C)}t.bindBuffer(t.UNIFORM_BUFFER,null)}function u(T,w,b,C){if(h(T,w,b,C)===!0){let{__offset:D,value:_}=T;if(Array.isArray(_)){let M=0;for(let P=0;P<_.length;P++){let V=_[P],N=S(V,!0);d(V,T.__data,M),M+=N.storage/Float32Array.BYTES_PER_ELEMENT}}else d(_,T.__data,0);t.bufferSubData(t.UNIFORM_BUFFER,D,T.__data)}}function d(T,w,b){if(typeof T==="number"||typeof T==="boolean")w[b]=T;else if(T.isMatrix3)w[b]=T.elements[0],w[b+1]=T.elements[1],w[b+2]=T.elements[2],w[b+3]=0,w[b+4]=T.elements[3],w[b+5]=T.elements[4],w[b+6]=T.elements[5],w[b+7]=0,w[b+8]=T.elements[6],w[b+9]=T.elements[7],w[b+10]=T.elements[8],w[b+11]=0;else if(ArrayBuffer.isView(T))w.set(T.subarray(0,w.length-b),b);else T.toArray(w,b)}function h(T,w,b,C){let D=T.value,_=w+"_"+b;if(Array.isArray(D)){if(C[_]===void 0)C[_]=[];let M=C[_],P=!1;for(let V=0;V<D.length;V++)if(f(D[V],M,V)===!0)P=!0;return P}return f(D,C,_)}function f(T,w,b){if(w[b]===void 0){if(typeof T==="number"||typeof T==="boolean")w[b]=T;else if(ArrayBuffer.isView(T))w[b]=T.slice();else w[b]=T.clone();return!0}else{let C=w[b];if(typeof T==="number"||typeof T==="boolean"){if(C!==T)return w[b]=T,!0}else if(ArrayBuffer.isView(T))return!0;else if(C.equals(T)===!1)return C.copy(T),!0}return!1}function g(T){let w=T.uniforms,b=0,C=16;for(let _=0,M=w.length;_<M;_++){let P=Array.isArray(w[_])?w[_]:[w[_]];for(let V=0,N=P.length;V<N;V++){let W=P[V],rt=Array.isArray(W.value)?W.value:[W.value],I=Array.isArray(w[_])||Array.isArray(W.value),Y=b;for(let k=0,J=rt.length;k<J;k++){let nt=rt[k],ot=S(nt,I),pt=b%C,Ft=pt%ot.boundary,ct=pt+Ft;if(b+=Ft,ct!==0&&C-ct<ot.storage)b+=C-ct;if(k===0)Y=b;b+=ot.storage}let j=W.type==="int"?Int32Array:W.type==="uint"?Uint32Array:Float32Array;W.__data=new j((b-Y)/Float32Array.BYTES_PER_ELEMENT),W.__offset=Y}}let D=b%C;if(D>0)b+=C-D;return T.__size=b,T.__cache={},this}function S(T,w){let b={boundary:0,storage:0};if(typeof T==="number"||typeof T==="boolean")b.boundary=4,b.storage=4;else if(T.isVector2)b.boundary=8,b.storage=8;else if(T.isVector3||T.isColor)b.boundary=16,b.storage=12;else if(T.isVector4)b.boundary=16,b.storage=16;else if(T.isMatrix3)b.boundary=16,b.storage=48;else if(T.isMatrix4)b.boundary=16,b.storage=64;else if(T.isTexture)te("WebGLRenderer: Texture samplers can not be part of an uniforms group.");else if(ArrayBuffer.isView(T))b.boundary=16,b.storage=T.byteLength;else te("WebGLRenderer: Unsupported uniform value type.",T);if(w===!0)b.boundary=16,b.storage=Math.ceil(b.storage/16)*16;return b}function p(T){let w=T.target;w.removeEventListener("dispose",p),t.deleteBuffer(s[w.id]),delete s[w.id],delete r[w.id]}function m(){for(let T in s)t.deleteBuffer(s[T]);s={},r={}}return{bind:a,update:o,dispose:m}}var Yx=new Uint16Array([12469,15057,12620,14925,13266,14620,13807,14376,14323,13990,14545,13625,14713,13328,14840,12882,14931,12528,14996,12233,15039,11829,15066,11525,15080,11295,15085,10976,15082,10705,15073,10495,13880,14564,13898,14542,13977,14430,14158,14124,14393,13732,14556,13410,14702,12996,14814,12596,14891,12291,14937,11834,14957,11489,14958,11194,14943,10803,14921,10506,14893,10278,14858,9960,14484,14039,14487,14025,14499,13941,14524,13740,14574,13468,14654,13106,14743,12678,14818,12344,14867,11893,14889,11509,14893,11180,14881,10751,14852,10428,14812,10128,14765,9754,14712,9466,14764,13480,14764,13475,14766,13440,14766,13347,14769,13070,14786,12713,14816,12387,14844,11957,14860,11549,14868,11215,14855,10751,14825,10403,14782,10044,14729,9651,14666,9352,14599,9029,14967,12835,14966,12831,14963,12804,14954,12723,14936,12564,14917,12347,14900,11958,14886,11569,14878,11247,14859,10765,14828,10401,14784,10011,14727,9600,14660,9289,14586,8893,14508,8533,15111,12234,15110,12234,15104,12216,15092,12156,15067,12010,15028,11776,14981,11500,14942,11205,14902,10752,14861,10393,14812,9991,14752,9570,14682,9252,14603,8808,14519,8445,14431,8145,15209,11449,15208,11451,15202,11451,15190,11438,15163,11384,15117,11274,15055,10979,14994,10648,14932,10343,14871,9936,14803,9532,14729,9218,14645,8742,14556,8381,14461,8020,14365,7603,15273,10603,15272,10607,15267,10619,15256,10631,15231,10614,15182,10535,15118,10389,15042,10167,14963,9787,14883,9447,14800,9115,14710,8665,14615,8318,14514,7911,14411,7507,14279,7198,15314,9675,15313,9683,15309,9712,15298,9759,15277,9797,15229,9773,15166,9668,15084,9487,14995,9274,14898,8910,14800,8539,14697,8234,14590,7790,14479,7409,14367,7067,14178,6621,15337,8619,15337,8631,15333,8677,15325,8769,15305,8871,15264,8940,15202,8909,15119,8775,15022,8565,14916,8328,14804,8009,14688,7614,14569,7287,14448,6888,14321,6483,14088,6171,15350,7402,15350,7419,15347,7480,15340,7613,15322,7804,15287,7973,15229,8057,15148,8012,15046,7846,14933,7611,14810,7357,14682,7069,14552,6656,14421,6316,14251,5948,14007,5528,15356,5942,15356,5977,15353,6119,15348,6294,15332,6551,15302,6824,15249,7044,15171,7122,15070,7050,14949,6861,14818,6611,14679,6349,14538,6067,14398,5651,14189,5311,13935,4958,15359,4123,15359,4153,15356,4296,15353,4646,15338,5160,15311,5508,15263,5829,15188,6042,15088,6094,14966,6001,14826,5796,14678,5543,14527,5287,14377,4985,14133,4586,13869,4257,15360,1563,15360,1642,15358,2076,15354,2636,15341,3350,15317,4019,15273,4429,15203,4732,15105,4911,14981,4932,14836,4818,14679,4621,14517,4386,14359,4156,14083,3795,13808,3437,15360,122,15360,137,15358,285,15355,636,15344,1274,15322,2177,15281,2765,15215,3223,15120,3451,14995,3569,14846,3567,14681,3466,14511,3305,14344,3121,14037,2800,13753,2467,15360,0,15360,1,15359,21,15355,89,15346,253,15325,479,15287,796,15225,1148,15133,1492,15008,1749,14856,1882,14685,1886,14506,1783,14324,1608,13996,1398,13702,1183]),gi=null;function Zx(){if(gi===null)gi=new cs(Yx,16,16,as,qn),gi.name="DFG_LUT",gi.minFilter=bn,gi.magFilter=bn,gi.wrapS=La,gi.wrapT=La,gi.generateMipmaps=!1,gi.needsUpdate=!0;return gi}class Vc{constructor(t={}){let{canvas:e=Ju(),context:n=null,depth:i=!0,stencil:s=!1,alpha:r=!1,antialias:a=!1,premultipliedAlpha:o=!0,preserveDrawingBuffer:l=!1,powerPreference:c="default",failIfMajorPerformanceCaveat:u=!1,reversedDepthBuffer:d=!1,outputBufferType:h=ii}=t;this.isWebGLRenderer=!0;let f;if(n!==null){if(typeof WebGLRenderingContext<"u"&&n instanceof WebGLRenderingContext)throw Error("THREE.WebGLRenderer: WebGL 1 is not supported since r163.");f=n.getContextAttributes().alpha}else f=r;let g=h,S=new Set([bl,Sl,Ml]),p=new Set([ii,Hi,Er,rs,vl,yl]),m=new Uint32Array(4),T=new Int32Array(4),w={textures:[],min:[],max:[],resolution:[]},b=null,C=null,D=[],_=[],M=null;this.domElement=e,this.debug={checkShaderErrors:!0,diagnostics:{keywords:!1},onShaderError:null},this.autoClear=!0,this.autoClearColor=!0,this.autoClearDepth=!0,this.autoClearStencil=!0,this.sortObjects=!0,this.clippingPlanes=[],this.localClippingEnabled=!1,this.toneMapping=mi,this.toneMappingExposure=1,this.transmissionResolutionScale=1;let P=this,V=!1,N=null,W=null,rt=null,I=null;this._outputColorSpace=qs;let Y=0,j=0,k=null,J=-1,nt=null,ot=new Ye,pt=new Ye,Ft=null,ct=new ae(0),mt=0,{width:Bt,height:$t}=e,Yt=1,Ut=null,xe=null,le=new Ye(0,0,Bt,$t),Kt=new Ye(0,0,Bt,$t),de=!1,dt=new ns,vt=new Wa,St=!1,Nt=!1,gt=new Re,Vt=new B,Ot=new Ye,Qt={background:null,fog:null,environment:null,overrideMaterial:null,isScene:!0},he=!1;function Ae(){return k===null?Yt:1}let O=n;function $e(y,U){return e.getContext(y,U)}let se,He,At,Ce,Jt,ne,Ve,E,x,q,K,ht,ft,it,tt,at,yt,L,lt,st,_t,Mt,Et;try{let y={alpha:!0,depth:i,stencil:s,antialias:a,premultipliedAlpha:o,preserveDrawingBuffer:l,powerPreference:c,failIfMajorPerformanceCaveat:u};if("setAttribute"in e)e.setAttribute("data-engine",`three.js r${nu}`);if(e.addEventListener("webglcontextlost",It,!1),e.addEventListener("webglcontextrestored",qt,!1),e.addEventListener("webglcontextcreationerror",ce,!1),O===null){if(O=$e("webgl2",y),O===null)if($e("webgl2"))throw Error("THREE.WebGLRenderer: Error creating WebGL context with your selected attributes.");else throw Error("THREE.WebGLRenderer: Error creating WebGL context.")}Wt()}catch(y){throw e.removeEventListener("webglcontextlost",It,!1),e.removeEventListener("webglcontextrestored",qt,!1),e.removeEventListener("webglcontextcreationerror",ce,!1),ee("WebGLRenderer: "+y.message),y}function Wt(){if(se=new r_(O),se.init(),_t=new Gx(O,se),He=new Z0(O,se,t,_t),At=new zx(O,se),He.reversedDepthBuffer&&d)At.buffers.depth.setReversed(!0);W=O.createFramebuffer(),rt=O.createFramebuffer(),I=O.createFramebuffer(),Ce=new l_(O),Jt=new Tx,ne=new kx(O,se,At,Jt,He,_t,Ce),Ve=new s_(P),E=new hm(O),Mt=new q0(O,E),x=new a_(O,E,Ce,Mt),q=new h_(O,x,E,Mt,Ce),L=new c_(O,He,ne),tt=new J0(Jt),K=new Ex(P,Ve,se,He,Mt,tt),ht=new Xx(P,Jt),ft=new Ax,it=new Nx(se),yt=new X0(P,Ve,At,q,f,o),at=new Bx(P,q,He),Et=new qx(O,Ce,He,At),lt=new Y0(O,se,Ce),st=new o_(O,se,Ce),Ce.programs=K.programs,P.capabilities=He,P.extensions=se,P.properties=Jt,P.renderLists=ft,P.shadowMap=at,P.state=At,P.info=Ce}if(g!==ii)M=new d_(g,e.width,e.height,a,i,s);let kt=new Jd(P,O);this.xr=kt,this.getContext=function(){return O},this.getContextAttributes=function(){return O.getContextAttributes()},this.forceContextLoss=function(){let y=se.get("WEBGL_lose_context");if(y)y.loseContext()},this.forceContextRestore=function(){let y=se.get("WEBGL_lose_context");if(y)y.restoreContext()},this.getPixelRatio=function(){return Yt},this.setPixelRatio=function(y){if(y===void 0)return;Yt=y,this.setSize(Bt,$t,!1)},this.getSize=function(y){return y.set(Bt,$t)},this.setSize=function(y,U,Q=!0){if(kt.isPresenting){te("WebGLRenderer: Can't change size while VR device is presenting.");return}if(Bt=y,$t=U,e.width=Math.floor(y*Yt),e.height=Math.floor(U*Yt),Q===!0)e.style.width=y+"px",e.style.height=U+"px";if(M!==null)M.setSize(e.width,e.height);this.setViewport(0,0,y,U)},this.getDrawingBufferSize=function(y){return y.set(Bt*Yt,$t*Yt).floor()},this.setDrawingBufferSize=function(y,U,Q){Bt=y,$t=U,Yt=Q,e.width=Math.floor(y*Q),e.height=Math.floor(U*Q),this.setViewport(0,0,y,U)},this.setEffects=function(y){if(g===ii){ee("WebGLRenderer: setEffects() requires outputBufferType set to HalfFloatType or FloatType.");return}if(y){for(let U=0;U<y.length;U++)if(y[U].isOutputPass===!0){te("WebGLRenderer: OutputPass is not needed in setEffects(). Tone mapping and color space conversion are applied automatically.");break}}M.setEffects(y||[])},this.getCurrentViewport=function(y){return y.copy(ot)},this.getViewport=function(y){return y.copy(le)},this.setViewport=function(y,U,Q,G){if(y.isVector4)le.set(y.x,y.y,y.z,y.w);else le.set(y,U,Q,G);At.viewport(ot.copy(le).multiplyScalar(Ae()).round())},this.getScissor=function(y){return y.copy(Kt)},this.setScissor=function(y,U,Q,G){if(y.isVector4)Kt.set(y.x,y.y,y.z,y.w);else Kt.set(y,U,Q,G);At.scissor(pt.copy(Kt).multiplyScalar(Ae()).round())},this.getScissorTest=function(){return de},this.setScissorTest=function(y){At.setScissorTest(de=y)},this.setOpaqueSort=function(y){Ut=y},this.setTransparentSort=function(y){xe=y},this.getClearColor=function(y){return y.copy(yt.getClearColor())},this.setClearColor=function(){yt.setClearColor(...arguments)},this.getClearAlpha=function(){return yt.getClearAlpha()},this.setClearAlpha=function(){yt.setClearAlpha(...arguments)},this.clear=function(y=!0,U=!0,Q=!0){let G=0;if(y){let H=!1;if(k!==null){let wt=k.texture.format;H=S.has(wt)}if(H){let wt=k.texture.type,Gt=p.has(wt),Tt=yt.getClearColor(),Lt=yt.getClearAlpha(),{r:Xt,g:re,b:fe}=Tt;if(Gt)m[0]=Xt,m[1]=re,m[2]=fe,m[3]=Lt,O.clearBufferuiv(O.COLOR,0,m);else T[0]=Xt,T[1]=re,T[2]=fe,T[3]=Lt,O.clearBufferiv(O.COLOR,0,T)}else G|=O.COLOR_BUFFER_BIT}if(U)G|=O.DEPTH_BUFFER_BIT,this.state.buffers.depth.setMask(!0);if(Q)G|=O.STENCIL_BUFFER_BIT,this.state.buffers.stencil.setMask(4294967295);if(G!==0)O.clear(G)},this.clearColor=function(){this.clear(!0,!1,!1)},this.clearDepth=function(){this.clear(!1,!0,!1)},this.clearStencil=function(){this.clear(!1,!1,!0)},this.setNodesHandler=function(y){y.setRenderer(this),N=y},this.dispose=function(){e.removeEventListener("webglcontextlost",It,!1),e.removeEventListener("webglcontextrestored",qt,!1),e.removeEventListener("webglcontextcreationerror",ce,!1),yt.dispose(),ft.dispose(),it.dispose(),ne.dispose(),Jt.dispose(),Ve.dispose(),q.dispose(),x.dispose(),Mt.dispose(),Et.dispose(),K.dispose(),kt.dispose(),kt.removeEventListener("sessionstart",ai),kt.removeEventListener("sessionend",mn),oi.stop()};function It(y){y.preventDefault(),lc("WebGLRenderer: Context Lost."),V=!0}function qt(){lc("WebGLRenderer: Context Restored."),V=!1;let y=Ce.autoReset,U=at.enabled,Q=at.autoUpdate,G=at.needsUpdate,H=at.type;Wt(),Ce.autoReset=y,at.enabled=U,at.autoUpdate=Q,at.needsUpdate=G,at.type=H}function ce(y){ee("WebGLRenderer: A WebGL context could not be created. Reason: ",y.statusMessage)}function Rt(y){let U=y.target;U.removeEventListener("dispose",Rt),Ee(U)}function Ee(y){Be(y),Jt.remove(y)}function Be(y){let U=Jt.get(y).programs;if(U!==void 0){if(U.forEach(function(Q){K.releaseProgram(Q)}),y.isShaderMaterial)K.releaseShaderCache(y)}}this.renderBufferDirect=function(y,U,Q,G,H,wt){if(U===null)U=Qt;let Gt=H.isMesh&&H.matrixWorld.determinantAffine()<0,Tt=vs(y,U,Q,G,H);At.setMaterial(G,Gt);let Lt=Q.index,Xt=1;if(G.wireframe===!0){if(Lt=x.getWireframeAttribute(Q),Lt===void 0)return;Xt=2}let re=Q.drawRange,fe=Q.attributes.position,zt=re.start*Xt,pe=(re.start+re.count)*Xt;if(wt!==null)zt=Math.max(zt,wt.start*Xt),pe=Math.min(pe,(wt.start+wt.count)*Xt);if(Lt!==null)zt=Math.max(zt,0),pe=Math.min(pe,Lt.count);else if(fe!==void 0&&fe!==null)zt=Math.max(zt,0),pe=Math.min(pe,fe.count);let We=pe-zt;if(We<0||We===1/0)return;Mt.setup(H,G,Tt,Q,Lt);let Pe,Ie=lt;if(Lt!==null)Pe=E.get(Lt),Ie=st,Ie.setIndex(Pe);if(H.isMesh)if(G.wireframe===!0)At.setLineWidth(G.wireframeLinewidth*Ae()),Ie.setMode(O.LINES);else Ie.setMode(O.TRIANGLES);else if(H.isLine){let je=G.linewidth;if(je===void 0)je=1;if(At.setLineWidth(je*Ae()),H.isLineSegments)Ie.setMode(O.LINES);else if(H.isLineLoop)Ie.setMode(O.LINE_LOOP);else Ie.setMode(O.LINE_STRIP)}else if(H.isPoints)Ie.setMode(O.POINTS);else if(H.isSprite)Ie.setMode(O.TRIANGLES);if(H.isBatchedMesh)if(!se.get("WEBGL_multi_draw")){let{_multiDrawStarts:je,_multiDrawCounts:Ht,_multiDrawCount:nn}=H,ge=Lt?E.get(Lt).bytesPerElement:1,Fn=Jt.get(G).currentProgram.getUniforms();for(let sn=0;sn<nn;sn++)Fn.setValue(O,"_gl_DrawID",sn),Ie.render(je[sn]/ge,Ht[sn])}else Ie.renderMultiDraw(H._multiDrawStarts,H._multiDrawCounts,H._multiDrawCount);else if(H.isInstancedMesh)Ie.renderInstances(zt,We,H.count);else if(Q.isInstancedBufferGeometry){let je=Q._maxInstanceCount!==void 0?Q._maxInstanceCount:1/0,Ht=Math.min(Q.instanceCount,je);Ie.renderInstances(zt,We,Ht)}else Ie.render(zt,We)};function yn(y,U,Q,G){if(N!==null&&y.isNodeMaterial)N.setObject(G,y);if(St===!0)tt.setState(y,Q,!1);if(y.transparent===!0&&y.side===Xn&&y.forceSinglePass===!1)y.side=xn,y.needsUpdate=!0,Li(y,U,G),y.side=Gs,y.needsUpdate=!0,Li(y,U,G),y.side=Xn;else Li(y,U,G)}this.compile=function(y,U,Q=null){if(Q===null)Q=y;if(N!==null)N.renderStart(y,U,Q);if(C=it.get(Q),C.init(U),_.push(C),Q.traverseVisible(function(H){if(H.isLight&&H.layers.test(U.layers)){if(C.pushLight(H),H.castShadow)C.pushShadow(H)}}),y!==Q)y.traverseVisible(function(H){if(H.isLight&&H.layers.test(U.layers)){if(C.pushLight(H),H.castShadow)C.pushShadow(H)}});if(C.setupLights(),N!==null)N.updateLights(C.state.lightsArray);if(Nt=this.localClippingEnabled,St=tt.init(this.clippingPlanes,Nt),St===!0)tt.setGlobalState(this.clippingPlanes,U);if(N!==null)at.render(C.state.shadowsArray,Q,U);let G=new Set;if(y.traverse(function(H){if(!(H.isMesh||H.isPoints||H.isLine||H.isSprite))return;let wt=H.material;if(wt)if(Array.isArray(wt))for(let Gt=0;Gt<wt.length;Gt++){let Tt=wt[Gt];yn(Tt,Q,U,H),G.add(Tt)}else yn(wt,Q,U,H),G.add(wt)}),C=_.pop(),N!==null)N.renderEnd();return G},this.compileAsync=function(y,U,Q=null){let G=this.compile(y,U,Q);return new Promise((H)=>{function wt(){if(G.forEach(function(Gt){let Lt=Jt.get(Gt).currentProgram;if(Lt===void 0||Lt.isReady())G.delete(Gt)}),G.size===0){H(y);return}setTimeout(wt,10)}if(se.get("KHR_parallel_shader_compile")!==null)wt();else setTimeout(wt,10)})};let ri=null;function X(y){if(ri)ri(y)}function ai(){oi.stop()}function mn(){oi.start()}let oi=new Nd;if(oi.setAnimationLoop(X),typeof self<"u")oi.setContext(self);this.setAnimationLoop=function(y){ri=y,kt.setAnimationLoop(y),y===null?oi.stop():oi.start()},kt.addEventListener("sessionstart",ai),kt.addEventListener("sessionend",mn),this.render=function(y,U){if(U!==void 0&&U.isCamera!==!0){ee("WebGLRenderer.render: camera is not an instance of THREE.Camera.");return}if(V===!0)return;if(N!==null)N.renderStart(y,U);let Q=kt.enabled===!0&&kt.isPresenting===!0,G=M!==null&&(k===null||Q)&&M.begin(P,k);if(y.matrixWorldAutoUpdate===!0)y.updateMatrixWorld();if(U.parent===null&&U.matrixWorldAutoUpdate===!0)U.updateMatrixWorld();if(kt.enabled===!0&&kt.isPresenting===!0&&(M===null||M.isCompositing()===!1)){if(kt.cameraAutoUpdate===!0)kt.updateCamera(U);U=kt.getCamera()}if(y.isScene===!0)y.onBeforeRender(P,y,U,k);if(C=it.get(y,_.length),C.init(U),C.state.textureUnits=ne.getTextureUnits(),_.push(C),gt.multiplyMatrices(U.projectionMatrix,U.matrixWorldInverse),U.isArrayCamera)vt.setFromArrayCamera(U);else dt.setFromProjectionMatrix(gt,oc,U.reversedDepth);if(Nt=this.localClippingEnabled,St=tt.init(this.clippingPlanes,Nt),b=ft.get(y,D.length),b.init(),D.push(b),this.info.render.frame++,kt.enabled===!0&&kt.isPresenting===!0){let Gt=P.xr.getDepthSensingMesh();if(Gt!==null)Te(Gt,U,-1/0,P.sortObjects)}if(Te(y,U,0,P.sortObjects),b.finish(),N!==null)N.updateLights(C.state.lightsArray);if(P.sortObjects===!0)b.sort(Ut,xe);if(he=kt.enabled===!1||kt.isPresenting===!1||kt.hasDepthSensing()===!1,he)yt.addToRenderList(b,y);if(this.info.autoReset===!0)this.info.reset();if(St===!0)tt.beginShadows();let H=C.state.shadowsArray;if(at.render(H,y,U),St===!0)tt.endShadows();if((G&&M.hasRenderPass())===!1){let Gt=b.opaque,Tt=b.transmissive;if(C.setupLights(),U.isArrayCamera){let Lt=U.cameras;if(Tt.length>0)for(let Xt=0,re=Lt.length;Xt<re;Xt++){let fe=Lt[Xt];hn(Gt,Tt,y,fe)}if(he)yt.render(y);for(let Xt=0,re=Lt.length;Xt<re;Xt++){let fe=Lt[Xt];Jn(b,y,fe,fe.viewport)}}else{if(Tt.length>0)hn(Gt,Tt,y,U);if(he)yt.render(y);Jn(b,y,U)}}if(k!==null&&j===0)ne.updateMultisampleRenderTarget(k),ne.updateRenderTargetMipmap(k);if(G)M.end(P);if(y.isScene===!0)y.onAfterRender(P,y,U);if(Mt.resetDefaultState(),J=-1,nt=null,_.pop(),_.length>0){if(C=_[_.length-1],ne.setTextureUnits(C.state.textureUnits),St===!0)tt.setGlobalState(P.clippingPlanes,C.state.camera)}else C=null;if(D.pop(),D.length>0)b=D[D.length-1];else b=null;if(N!==null)N.renderEnd()};function Te(y,U,Q,G){if(y.visible===!1)return;if(y.layers.test(U.layers)){if(y.isGroup)Q=y.renderOrder;else if(y.isLOD){if(y.autoUpdate===!0)y.update(U)}else if(y.isLight){if(C.pushLight(y),y.castShadow)C.pushShadow(y)}else if(y.isSprite){let Gt=U.isArrayCamera?vt:dt;if(!y.frustumCulled||y.intersectsFrustum(Gt)){if(G)Ot.setFromMatrixPosition(y.matrixWorld).applyMatrix4(gt);let Tt=q.update(y),Lt=y.material;if(Lt.visible)b.push(y,Tt,Lt,Q,Ot.z,null,U)}}else if(y.isMesh||y.isLine||y.isPoints){let Gt=U.isArrayCamera?vt:dt;if(!y.frustumCulled||y.intersectsFrustum(Gt)){let Tt=q.update(y),Lt=y.material;if(G){if(y.boundingSphere!==void 0){if(y.boundingSphere===null)y.computeBoundingSphere();Ot.copy(y.boundingSphere.center)}else{if(Tt.boundingSphere===null)Tt.computeBoundingSphere();Ot.copy(Tt.boundingSphere.center)}Ot.applyMatrix4(y.matrixWorld).applyMatrix4(gt)}if(Array.isArray(Lt)){let Xt=Tt.groups;for(let re=0,fe=Xt.length;re<fe;re++){let zt=Xt[re],pe=Lt[zt.materialIndex];if(pe&&pe.visible)b.push(y,Tt,pe,Q,Ot.z,zt,U)}}else if(Lt.visible)b.push(y,Tt,Lt,Q,Ot.z,null,U)}}}let wt=y.children;for(let Gt=0,Tt=wt.length;Gt<Tt;Gt++)Te(wt[Gt],U,Q,G)}function Jn(y,U,Q,G){let{opaque:H,transmissive:wt,transparent:Gt}=y;if(C.setupLightsView(Q),St===!0)tt.setGlobalState(P.clippingPlanes,Q);if(G)At.viewport(ot.copy(G));if(H.length>0)Ct(H,U,Q);if(wt.length>0)Ct(wt,U,Q);if(Gt.length>0)Ct(Gt,U,Q);At.buffers.depth.setTest(!0),At.buffers.depth.setMask(!0),At.buffers.color.setMask(!0),At.setPolygonOffset(!1)}function hn(y,U,Q,G){if((Q.isScene===!0?Q.overrideMaterial:null)!==null)return;if(C.state.transmissionRenderTarget[G.id]===void 0){let zt=se.has("EXT_color_buffer_half_float")||se.has("EXT_color_buffer_float");C.state.transmissionRenderTarget[G.id]=new Rn(1,1,{generateMipmaps:!0,type:zt?qn:ii,minFilter:Gi,samples:Math.max(4,He.samples),stencilBuffer:s,resolveDepthBuffer:!1,resolveStencilBuffer:!1,storeMultisampledDepthBuffer:!1,storeMultisampledStencilBuffer:!1,colorSpace:Se.workingColorSpace})}let wt=C.state.transmissionRenderTarget[G.id],Gt=G.viewport||ot;wt.setSize(Gt.z*P.transmissionResolutionScale,Gt.w*P.transmissionResolutionScale);let Tt=P.getRenderTarget(),Lt=P.getActiveCubeFace(),Xt=P.getActiveMipmapLevel();if(P.setRenderTarget(wt),P.getClearColor(ct),mt=P.getClearAlpha(),mt<1)P.setClearColor(16777215,.5);if(P.clear(),he)yt.render(Q);let re=P.toneMapping;P.toneMapping=mi;let fe=G.viewport;if(G.viewport!==void 0)G.viewport=void 0;if(C.setupLightsView(G),St===!0)tt.setGlobalState(P.clippingPlanes,G);if(Ct(y,Q,G),ne.updateMultisampleRenderTarget(wt),ne.updateRenderTargetMipmap(wt),se.has("WEBGL_multisampled_render_to_texture")===!1){let zt=!1;for(let pe=0,We=U.length;pe<We;pe++){let Pe=U[pe],{object:Ie,geometry:je,material:Ht,group:nn}=Pe;if(Ht.side===Xn&&Ie.layers.test(G.layers)){let ge=Ht.side;Ht.side=xn,Ht.needsUpdate=!0,_s(Ie,Q,G,je,Ht,nn),Ht.side=ge,Ht.needsUpdate=!0,zt=!0}}if(zt===!0)ne.updateMultisampleRenderTarget(wt),ne.updateRenderTargetMipmap(wt)}if(P.setRenderTarget(Tt,Lt,Xt),P.setClearColor(ct,mt),fe!==void 0)G.viewport=fe;P.toneMapping=re}function Ct(y,U,Q){let G=U.isScene===!0?U.overrideMaterial:null;for(let H=0,wt=y.length;H<wt;H++){let Gt=y[H],{object:Tt,geometry:Lt,group:Xt}=Gt,re=Gt.material;if(re.allowOverride===!0&&G!==null)re=G;if(Tt.layers.test(Q.layers))_s(Tt,U,Q,Lt,re,Xt)}}function _s(y,U,Q,G,H,wt){if(N!==null&&H.isNodeMaterial)N.setObject(y,H);if(y.onBeforeRender(P,U,Q,G,H,wt),y.modelViewMatrix.multiplyMatrices(Q.matrixWorldInverse,y.matrixWorld),y.normalMatrix.getNormalMatrix(y.modelViewMatrix),H.onBeforeRender(P,U,Q,G,y,wt),H.transparent===!0&&H.side===Xn&&H.forceSinglePass===!1)H.side=xn,H.needsUpdate=!0,P.renderBufferDirect(Q,U,G,H,y,wt),H.side=Gs,H.needsUpdate=!0,P.renderBufferDirect(Q,U,G,H,y,wt),H.side=Xn;else P.renderBufferDirect(Q,U,G,H,y,wt);y.onAfterRender(P,U,Q,G,H,wt)}function Hr(y){let U=0;for(let Q of y)if(Q.texture!==null)U++;return U}function Li(y,U,Q){if(U.isScene!==!0)U=Qt;let G=Jt.get(y),H=C.state.lights,wt=C.state.shadowsArray,Gt=H.state.version,Tt=K.getParameters(y,H.state,wt,U,Q,C.state.lightProbeGridArray),Lt=K.getProgramCacheKey(Tt),Xt=G.programs;G.environment=y.isMeshStandardMaterial||y.isMeshLambertMaterial||y.isMeshPhongMaterial?U.environment:null,G.fog=U.fog;let re=y.isMeshStandardMaterial||y.isMeshLambertMaterial&&!y.envMap||y.isMeshPhongMaterial&&!y.envMap;if(G.envMap=Ve.get(y.envMap||G.environment,re),G.envMapRotation=G.environment!==null&&y.envMap===null?U.environmentRotation:y.envMapRotation,Xt===void 0)y.addEventListener("dispose",Rt),Xt=new Map,G.programs=Xt,G.programVariants=new Map;let fe=Xt.get(Lt);if(fe!==void 0){if(G.currentProgram===fe&&G.lightsStateVersion===Gt)return Vr(y,Tt),fe}else{if(Tt.uniforms=K.getUniforms(y),N!==null&&y.isNodeMaterial)N.build(y,Q,Tt);y.onBeforeCompile(Tt,P),fe=K.acquireProgram(Tt,Lt),Xt.set(Lt,fe),G.uniforms=Tt.uniforms}let zt=G.uniforms;if(!y.isShaderMaterial&&!y.isRawShaderMaterial||y.clipping===!0)zt.clippingPlanes=tt.uniform;if(Vr(y,Tt),G.needsLights=Tn(y),G.lightsStateVersion=Gt,G.needsLights)zt.ambientLightColor.value=H.state.ambient,zt.lightProbe.value=H.state.probe,zt.sunLights.value=H.state.sun,zt.sunLightShadows.value=H.state.sunShadow,zt.directionalLights.value=H.state.directional,zt.directionalLightShadows.value=H.state.directionalShadow,zt.spotLights.value=H.state.spot,zt.spotLightShadows.value=H.state.spotShadow,zt.rectAreaLights.value=H.state.rectArea,zt.ltc_1.value=H.state.rectAreaLTC1,zt.ltc_2.value=H.state.rectAreaLTC2,zt.pointLights.value=H.state.point,zt.pointLightShadows.value=H.state.pointShadow,zt.hemisphereLights.value=H.state.hemi,zt.sunShadowMatrix.value=H.state.sunShadowMatrix,zt.sunShadowCascade.value=H.state.sunShadowCascade,zt.directionalShadowMatrix.value=H.state.directionalShadowMatrix,zt.spotLightMatrix.value=H.state.spotLightMatrix,zt.spotLightMap.value=H.state.spotLightMap,zt.pointShadowMatrix.value=H.state.pointShadowMatrix;return G.numLightProbeGrids=Hr(C.state.lightProbeGridArray),G.currentProgram=fe,G.uniformsList=null,fe}function ve(y,U,Q,G,H){let wt=Jt.get(y),Gt=wt.currentProgram.id+","+G+","+H,Tt=wt.programVariants.get(Gt);if(Tt===void 0)Tt=Li(y,U,Q),wt.programVariants.set(Gt,Tt);else wt.currentProgram=Tt,wt.uniformsList=null,wt.outputColorSpace=G,wt.toneMapping=H;return Tt}function xs(y){if(y.uniformsList===null){let U=y.currentProgram.getUniforms();y.uniformsList=kr.seqWithValue(U.seq,y.uniforms)}return y.uniformsList}function Vr(y,U){let Q=Jt.get(y);Q.outputColorSpace=U.outputColorSpace,Q.batching=U.batching,Q.batchingColor=U.batchingColor,Q.instancing=U.instancing,Q.instancingColor=U.instancingColor,Q.instancingMorph=U.instancingMorph,Q.skinning=U.skinning,Q.morphTargets=U.morphTargets,Q.morphNormals=U.morphNormals,Q.morphColors=U.morphColors,Q.morphTargetsCount=U.morphTargetsCount,Q.numClippingPlanes=U.numClippingPlanes,Q.numIntersection=U.numClipIntersection,Q.vertexAlphas=U.vertexAlphas,Q.vertexTangents=U.vertexTangents,Q.toneMapping=U.toneMapping}function vs(y,U,Q,G,H){if(U.isScene!==!0)U=Qt;ne.resetTextureUnits();let wt=U.fog,Gt=G.isMeshStandardMaterial||G.isMeshLambertMaterial||G.isMeshPhongMaterial?U.environment:null,Tt=k===null?P.outputColorSpace:k.isXRRenderTarget===!0?k.texture.colorSpace:Se.workingColorSpace,Lt=G.isMeshStandardMaterial||G.isMeshLambertMaterial&&!G.envMap||G.isMeshPhongMaterial&&!G.envMap,Xt=Ve.get(G.envMap||Gt,Lt),re=G.vertexColors===!0&&!!Q.attributes.color&&Q.attributes.color.itemSize===4,fe=!!Q.attributes.tangent&&(!!G.normalMap||G.anisotropy>0),zt=!!Q.morphAttributes.position,pe=!!Q.morphAttributes.normal,We=!!Q.morphAttributes.color,Pe=mi;if(G.toneMapped){if(k===null||k.isXRRenderTarget===!0)Pe=P.toneMapping}let Ie=Q.morphAttributes.position||Q.morphAttributes.normal||Q.morphAttributes.color,je=Ie!==void 0?Ie.length:0,Ht=Jt.get(G),nn=C.state.lights;if(St===!0){if(Nt===!0||y!==nt){let ze=y===nt&&G.id===J;tt.setState(G,y,ze)}}let ge=!1,Fn=!1;if(G.version===Ht.__version){if(Ht.needsLights&&Ht.lightsStateVersion!==nn.state.version)ge=!0;else if(H.isBatchedMesh&&Ht.batching===!1)ge=!0;else if(!H.isBatchedMesh&&Ht.batching===!0)ge=!0;else if(H.isBatchedMesh&&Ht.batchingColor===!0&&H._colorsTexture===null)ge=!0;else if(H.isBatchedMesh&&Ht.batchingColor===!1&&H._colorsTexture!==null)ge=!0;else if(H.isInstancedMesh&&Ht.instancing===!1)ge=!0;else if(!H.isInstancedMesh&&Ht.instancing===!0)ge=!0;else if(H.isSkinnedMesh&&Ht.skinning===!1)ge=!0;else if(!H.isSkinnedMesh&&Ht.skinning===!0)ge=!0;else if(H.isInstancedMesh&&Ht.instancingColor===!0&&H.instanceColor===null)ge=!0;else if(H.isInstancedMesh&&Ht.instancingColor===!1&&H.instanceColor!==null)ge=!0;else if(H.isInstancedMesh&&Ht.instancingMorph===!0&&H.morphTexture===null)ge=!0;else if(H.isInstancedMesh&&Ht.instancingMorph===!1&&H.morphTexture!==null)ge=!0;else if(Ht.envMap!==Xt)ge=!0;else if(G.fog===!0&&Ht.fog!==wt)ge=!0;else if(Ht.numClippingPlanes!==void 0&&(Ht.numClippingPlanes!==tt.numPlanes||Ht.numIntersection!==tt.numIntersection))ge=!0;else if(Ht.vertexAlphas!==re)ge=!0;else if(Ht.vertexTangents!==fe)ge=!0;else if(Ht.morphTargets!==zt)ge=!0;else if(Ht.morphNormals!==pe)ge=!0;else if(Ht.morphColors!==We)ge=!0;else if(Ht.morphTargetsCount!==je)ge=!0;else if(Ht.numLightProbeGrids!==Hr(C.state.lightProbeGridArray))ge=!0;else if(Ht.outputColorSpace!==Tt||Ht.toneMapping!==Pe)Fn=!0}else ge=!0,Ht.__version=G.version;let sn=Ht.currentProgram;if(ge===!0||Fn===!0){if(sn=Fn===!0?ve(G,U,H,Tt,Pe):Li(G,U,H),N&&G.isNodeMaterial)N.onUpdateProgram(G,sn,Ht)}let Ni=!1,li=!1,xi=!1,be=sn.getUniforms(),rn=Ht.uniforms;if(At.useProgram(sn.program))Ni=!0,li=!0,xi=!0;if(G.id!==J)J=G.id,li=!0;if(Ni||nt!==y){if(At.buffers.depth.getReversed()&&y.reversedDepth!==!0)y._reversedDepth=!0,y.updateProjectionMatrix();be.setValue(O,"projectionMatrix",y.projectionMatrix),be.setValue(O,"viewMatrix",y.matrixWorldInverse);let ie=be.map.cameraPosition;if(ie!==void 0)ie.setValue(O,Vt.setFromMatrixPosition(y.matrixWorld));if(He.logarithmicDepthBuffer)be.setValue(O,"logDepthBufFC",2/(Math.log(y.far+1)/Math.LN2));if(G.isMeshPhongMaterial||G.isMeshToonMaterial||G.isMeshLambertMaterial||G.isMeshBasicMaterial||G.isMeshStandardMaterial||G.isShaderMaterial)be.setValue(O,"isOrthographic",y.isOrthographicCamera===!0);if(nt!==y)nt=y,li=!0,xi=!0}if(Ht.needsLights){if(nn.state.sunShadowMap.length>0)be.setValue(O,"sunShadowMap",nn.state.sunShadowMap,ne);if(nn.state.directionalShadowMap.length>0)be.setValue(O,"directionalShadowMap",nn.state.directionalShadowMap,ne);if(nn.state.spotShadowMap.length>0)be.setValue(O,"spotShadowMap",nn.state.spotShadowMap,ne);if(nn.state.pointShadowMap.length>0)be.setValue(O,"pointShadowMap",nn.state.pointShadowMap,ne)}if(H.isSkinnedMesh){be.setOptional(O,H,"bindMatrix"),be.setOptional(O,H,"bindMatrixInverse");let ze=H.skeleton;if(ze){if(ze.boneTexture===null)ze.computeBoneTexture();be.setValue(O,"boneTexture",ze.boneTexture,ne)}}if(H.isBatchedMesh){if(be.setOptional(O,H,"batchingTexture"),be.setValue(O,"batchingTexture",H._matricesTexture,ne),be.setOptional(O,H,"batchingIdTexture"),be.setValue(O,"batchingIdTexture",H._indirectTexture,ne),be.setOptional(O,H,"batchingColorTexture"),H._colorsTexture!==null)be.setValue(O,"batchingColorTexture",H._colorsTexture,ne)}let In=Q.morphAttributes;if(In.position!==void 0||In.normal!==void 0||In.color!==void 0)L.update(H,Q,sn);if(li||Ht.receiveShadow!==H.receiveShadow)Ht.receiveShadow=H.receiveShadow,be.setValue(O,"receiveShadow",H.receiveShadow);if((G.isMeshStandardMaterial||G.isMeshLambertMaterial||G.isMeshPhongMaterial)&&G.envMap===null&&U.environment!==null)rn.envMapIntensity.value=U.environmentIntensity;if(rn.dfgLUT!==void 0)rn.dfgLUT.value=Zx();if(li){if(be.setValue(O,"toneMappingExposure",P.toneMappingExposure),Ht.needsLights)En(rn,xi);if(wt&&G.fog===!0)ht.refreshFogUniforms(rn,wt);if(ht.refreshMaterialUniforms(rn,G,Yt,$t,C.state.transmissionRenderTarget[y.id]),Ht.needsLights&&Ht.numLightProbeGrids>0){let ze=w,ie=0;for(let On of C.state.lightProbeGridArray){if(On.texture===null)continue;ze.textures[ie]=On.texture,ze.min[ie]=On.boundingBox.min,ze.max[ie]=On.boundingBox.max,ze.resolution[ie]=On.resolution,ie++}for(let On in ze)ze[On].length=ie;rn.probesSH.value=ze.textures,rn.probesMin.value=ze.min,rn.probesMax.value=ze.max,rn.probesResolution.value=ze.resolution}kr.upload(O,xs(Ht),rn,ne)}if(G.isShaderMaterial&&G.uniformsNeedUpdate===!0)kr.upload(O,xs(Ht),rn,ne),G.uniformsNeedUpdate=!1;if(G.isSpriteMaterial)be.setValue(O,"center",H.center);if(be.setValue(O,"modelViewMatrix",H.modelViewMatrix),be.setValue(O,"normalMatrix",H.normalMatrix),be.setValue(O,"modelMatrix",H.matrixWorld),G.uniformsGroups!==void 0){let ze=G.uniformsGroups;for(let ie=0,On=ze.length;ie<On;ie++){let er=ze[ie];Et.update(er,sn),Et.bind(er,sn)}}return sn}function En(y,U){y.ambientLightColor.needsUpdate=U,y.lightProbe.needsUpdate=U,y.sunLights.needsUpdate=U,y.sunLightShadows.needsUpdate=U,y.directionalLights.needsUpdate=U,y.directionalLightShadows.needsUpdate=U,y.pointLights.needsUpdate=U,y.pointLightShadows.needsUpdate=U,y.spotLights.needsUpdate=U,y.spotLightShadows.needsUpdate=U,y.rectAreaLights.needsUpdate=U,y.hemisphereLights.needsUpdate=U}function Tn(y){return y.isMeshLambertMaterial||y.isMeshToonMaterial||y.isMeshPhongMaterial||y.isMeshStandardMaterial||y.isShadowMaterial||y.isShaderMaterial&&y.lights===!0}this.getActiveCubeFace=function(){return Y},this.getActiveMipmapLevel=function(){return j},this.getRenderTarget=function(){return k},this.setRenderTargetTextures=function(y,U,Q){let G=Jt.get(y);if(G.__autoAllocateDepthBuffer=y.resolveDepthBuffer===!1,G.__autoAllocateDepthBuffer===!1)G.__useRenderToTexture=!1;Jt.get(y.texture).__webglTexture=U,Jt.get(y.depthTexture).__webglTexture=G.__autoAllocateDepthBuffer?void 0:Q,G.__hasExternalTextures=!0},this.setRenderTargetFramebuffer=function(y,U){let Q=Jt.get(y);Q.__webglFramebuffer=U,Q.__useDefaultFramebuffer=U===void 0},this.setRenderTarget=function(y,U=0,Q=0){k=y,Y=U,j=Q;let G=null,H=!1,wt=!1;if(y){let Tt=Jt.get(y);if(Tt.__useDefaultFramebuffer!==void 0){At.bindFramebuffer(O.FRAMEBUFFER,Tt.__webglFramebuffer),ot.copy(y.viewport),pt.copy(y.scissor),Ft=y.scissorTest,At.viewport(ot),At.scissor(pt),At.setScissorTest(Ft),J=-1;return}else if(Tt.__webglFramebuffer===void 0)ne.setupRenderTarget(y);else if(Tt.__hasExternalTextures)ne.rebindTextures(y,Jt.get(y.texture).__webglTexture,Jt.get(y.depthTexture).__webglTexture);else if(y.depthBuffer){let re=y.depthTexture;if(Tt.__boundDepthTexture!==re){if(re!==null&&Jt.has(re)&&(y.width!==re.image.width||y.height!==re.image.height))throw Error("THREE.WebGLRenderer: Attached DepthTexture is initialized to the incorrect size.");ne.setupDepthRenderbuffer(y)}}let Lt=y.texture;if(Lt.isData3DTexture||Lt.isDataArrayTexture||Lt.isCompressedArrayTexture)wt=!0;let Xt=Jt.get(y).__webglFramebuffer;if(y.isWebGLCubeRenderTarget){if(Array.isArray(Xt[U]))G=Xt[U][Q];else G=Xt[U];H=!0}else if(y.samples>0&&ne.useMultisampledRTT(y)===!1)G=Jt.get(y).__webglMultisampledFramebuffer;else if(Array.isArray(Xt))G=Xt[Q];else G=Xt;ot.copy(y.viewport),pt.copy(y.scissor),Ft=y.scissorTest}else ot.copy(le).multiplyScalar(Yt).floor(),pt.copy(Kt).multiplyScalar(Yt).floor(),Ft=de;if(Q!==0)G=W;if(At.bindFramebuffer(O.FRAMEBUFFER,G))At.drawBuffers(y,G);if(At.viewport(ot),At.scissor(pt),At.setScissorTest(Ft),H){let Tt=Jt.get(y.texture);O.framebufferTexture2D(O.FRAMEBUFFER,O.COLOR_ATTACHMENT0,O.TEXTURE_CUBE_MAP_POSITIVE_X+U,Tt.__webglTexture,Q)}else if(wt){let Tt=U;for(let Lt=0;Lt<y.textures.length;Lt++){let Xt=Jt.get(y.textures[Lt]);O.framebufferTextureLayer(O.FRAMEBUFFER,O.COLOR_ATTACHMENT0+Lt,Xt.__webglTexture,Q,Tt)}}else if(y!==null&&Q!==0){let Tt=Jt.get(y.texture);O.framebufferTexture2D(O.FRAMEBUFFER,O.COLOR_ATTACHMENT0,O.TEXTURE_2D,Tt.__webglTexture,Q)}J=-1};function Cn(y){let U=Jt.get(y);if(U.__readFormat!==y.format||U.__readType!==y.type)U.__readFormat=y.format,U.__readType=y.type,U.__formatReadable=He.textureFormatReadable(y.format),U.__typeReadable=He.textureTypeReadable(y.type);return U}if(this.readRenderTargetPixels=function(y,U,Q,G,H,wt,Gt,Tt=0){if(!(y&&y.isWebGLRenderTarget)){ee("WebGLRenderer.readRenderTargetPixels: renderTarget is not THREE.WebGLRenderTarget.");return}let Lt=Jt.get(y).__webglFramebuffer;if(y.isWebGLCubeRenderTarget&&Gt!==void 0){if(Lt=Lt[Gt],Array.isArray(Lt))Lt=Lt[0]}if(Lt){At.bindFramebuffer(O.FRAMEBUFFER,Lt);try{let Xt=y.textures[Tt],{format:re,type:fe}=Xt;if(y.textures.length>1)O.readBuffer(O.COLOR_ATTACHMENT0+Tt);let zt=Cn(Xt);if(zt.__formatReadable===!1){ee("WebGLRenderer.readRenderTargetPixels: renderTarget is not in RGBA or implementation defined format.");return}if(zt.__typeReadable===!1){ee("WebGLRenderer.readRenderTargetPixels: renderTarget is not in UnsignedByteType or implementation defined type.");return}if(U>=0&&U<=y.width-G&&(Q>=0&&Q<=y.height-H))O.readPixels(U,Q,G,H,_t.convert(re),_t.convert(fe),wt)}finally{let Xt=k!==null?Jt.get(k).__webglFramebuffer:null;At.bindFramebuffer(O.FRAMEBUFFER,Xt)}}},this.readRenderTargetPixelsAsync=async function(y,U,Q,G,H,wt,Gt,Tt=0){if(!(y&&y.isWebGLRenderTarget))throw Error("THREE.WebGLRenderer.readRenderTargetPixels: renderTarget is not THREE.WebGLRenderTarget.");let Lt=Jt.get(y).__webglFramebuffer;if(y.isWebGLCubeRenderTarget&&Gt!==void 0){if(Lt=Lt[Gt],Array.isArray(Lt))Lt=Lt[0]}if(Lt)if(U>=0&&U<=y.width-G&&(Q>=0&&Q<=y.height-H)){At.bindFramebuffer(O.FRAMEBUFFER,Lt);let Xt=y.textures[Tt],{format:re,type:fe}=Xt;if(y.textures.length>1)O.readBuffer(O.COLOR_ATTACHMENT0+Tt);let zt=Cn(Xt);if(zt.__formatReadable===!1)throw Error("THREE.WebGLRenderer.readRenderTargetPixelsAsync: renderTarget is not in RGBA or implementation defined format.");if(zt.__typeReadable===!1)throw Error("THREE.WebGLRenderer.readRenderTargetPixelsAsync: renderTarget is not in UnsignedByteType or implementation defined type.");let pe=O.createBuffer();O.bindBuffer(O.PIXEL_PACK_BUFFER,pe),O.bufferData(O.PIXEL_PACK_BUFFER,wt.byteLength,O.STREAM_READ),O.readPixels(U,Q,G,H,_t.convert(re),_t.convert(fe),0),O.bindBuffer(O.PIXEL_PACK_BUFFER,null);let We=k!==null?Jt.get(k).__webglFramebuffer:null;At.bindFramebuffer(O.FRAMEBUFFER,We);let Pe=O.fenceSync(O.SYNC_GPU_COMMANDS_COMPLETE,0);return O.flush(),await Ku(O,Pe,4),O.bindBuffer(O.PIXEL_PACK_BUFFER,pe),O.getBufferSubData(O.PIXEL_PACK_BUFFER,0,wt),O.bindBuffer(O.PIXEL_PACK_BUFFER,null),O.deleteBuffer(pe),O.deleteSync(Pe),wt}else throw Error("THREE.WebGLRenderer.readRenderTargetPixelsAsync: requested read bounds are out of range.")},this.copyFramebufferToTexture=function(y,U=null,Q=0){let G=Math.pow(2,-Q),H=Math.floor(y.image.width*G),wt=Math.floor(y.image.height*G),Gt=U!==null?U.x:0,Tt=U!==null?U.y:0;ne.setTexture2D(y,0),O.copyTexSubImage2D(O.TEXTURE_2D,Q,0,0,Gt,Tt,H,wt),At.unbindTexture()},this.copyTextureToTexture=function(y,U,Q=null,G=null,H=0,wt=0){let Gt,Tt,Lt,Xt,re,fe,zt,pe,We,Pe=y.isCompressedTexture?y.mipmaps[wt]:y.image;if(Q!==null)Gt=Q.max.x-Q.min.x,Tt=Q.max.y-Q.min.y,Lt=Q.isBox3?Q.max.z-Q.min.z:1,Xt=Q.min.x,re=Q.min.y,fe=Q.isBox3?Q.min.z:0;else{let be=Math.pow(2,-H);if(Gt=Math.floor(Pe.width*be),Tt=Math.floor(Pe.height*be),y.isDataArrayTexture)Lt=Pe.depth;else if(y.isData3DTexture)Lt=Math.floor(Pe.depth*be);else Lt=1;Xt=0,re=0,fe=0}if(G!==null)zt=G.x,pe=G.y,We=G.z;else zt=0,pe=0,We=0;let Ie=_t.convert(U.format),je=_t.convert(U.type),Ht;if(U.isData3DTexture)ne.setTexture3D(U,0),Ht=O.TEXTURE_3D;else if(U.isDataArrayTexture||U.isCompressedArrayTexture)ne.setTexture2DArray(U,0),Ht=O.TEXTURE_2D_ARRAY;else ne.setTexture2D(U,0),Ht=O.TEXTURE_2D;At.activeTexture(O.TEXTURE0),At.pixelStorei(O.UNPACK_FLIP_Y_WEBGL,U.flipY),At.pixelStorei(O.UNPACK_PREMULTIPLY_ALPHA_WEBGL,U.premultiplyAlpha),At.pixelStorei(O.UNPACK_ALIGNMENT,U.unpackAlignment);let nn=At.getParameter(O.UNPACK_ROW_LENGTH),ge=At.getParameter(O.UNPACK_IMAGE_HEIGHT),Fn=At.getParameter(O.UNPACK_SKIP_PIXELS),sn=At.getParameter(O.UNPACK_SKIP_ROWS),Ni=At.getParameter(O.UNPACK_SKIP_IMAGES);At.pixelStorei(O.UNPACK_ROW_LENGTH,Pe.width),At.pixelStorei(O.UNPACK_IMAGE_HEIGHT,Pe.height),At.pixelStorei(O.UNPACK_SKIP_PIXELS,Xt),At.pixelStorei(O.UNPACK_SKIP_ROWS,re),At.pixelStorei(O.UNPACK_SKIP_IMAGES,fe);let li=y.isDataArrayTexture||y.isData3DTexture,xi=U.isDataArrayTexture||U.isData3DTexture;if(y.isDepthTexture){let be=Jt.get(y),rn=Jt.get(U),In=Jt.get(be.__renderTarget),ze=Jt.get(rn.__renderTarget);At.bindFramebuffer(O.READ_FRAMEBUFFER,In.__webglFramebuffer),At.bindFramebuffer(O.DRAW_FRAMEBUFFER,ze.__webglFramebuffer);for(let ie=0;ie<Lt;ie++){if(li)O.framebufferTextureLayer(O.READ_FRAMEBUFFER,O.COLOR_ATTACHMENT0,Jt.get(y).__webglTexture,H,fe+ie),O.framebufferTextureLayer(O.DRAW_FRAMEBUFFER,O.COLOR_ATTACHMENT0,Jt.get(U).__webglTexture,wt,We+ie);O.blitFramebuffer(Xt,re,Xt+Gt,re+Tt,zt,pe,zt+Gt,pe+Tt,O.DEPTH_BUFFER_BIT,O.NEAREST)}At.bindFramebuffer(O.READ_FRAMEBUFFER,null),At.bindFramebuffer(O.DRAW_FRAMEBUFFER,null)}else if(H!==0||y.isRenderTargetTexture||Jt.has(y)){let be=Jt.get(y),rn=Jt.get(U);At.bindFramebuffer(O.READ_FRAMEBUFFER,rt),At.bindFramebuffer(O.DRAW_FRAMEBUFFER,I);for(let In=0;In<Lt;In++){if(li)O.framebufferTextureLayer(O.READ_FRAMEBUFFER,O.COLOR_ATTACHMENT0,be.__webglTexture,H,fe+In);else O.framebufferTexture2D(O.READ_FRAMEBUFFER,O.COLOR_ATTACHMENT0,O.TEXTURE_2D,be.__webglTexture,H);if(xi)O.framebufferTextureLayer(O.DRAW_FRAMEBUFFER,O.COLOR_ATTACHMENT0,rn.__webglTexture,wt,We+In);else O.framebufferTexture2D(O.DRAW_FRAMEBUFFER,O.COLOR_ATTACHMENT0,O.TEXTURE_2D,rn.__webglTexture,wt);if(H!==0)O.blitFramebuffer(Xt,re,Xt+Gt,re+Tt,zt,pe,zt+Gt,pe+Tt,O.COLOR_BUFFER_BIT,O.NEAREST);else if(xi)O.copyTexSubImage3D(Ht,wt,zt,pe,We+In,Xt,re,Gt,Tt);else O.copyTexSubImage2D(Ht,wt,zt,pe,Xt,re,Gt,Tt)}At.bindFramebuffer(O.READ_FRAMEBUFFER,null),At.bindFramebuffer(O.DRAW_FRAMEBUFFER,null)}else if(xi)if(y.isDataTexture||y.isData3DTexture)O.texSubImage3D(Ht,wt,zt,pe,We,Gt,Tt,Lt,Ie,je,Pe.data);else if(U.isCompressedArrayTexture)O.compressedTexSubImage3D(Ht,wt,zt,pe,We,Gt,Tt,Lt,Ie,Pe.data);else O.texSubImage3D(Ht,wt,zt,pe,We,Gt,Tt,Lt,Ie,je,Pe);else if(y.isDataTexture)O.texSubImage2D(O.TEXTURE_2D,wt,zt,pe,Gt,Tt,Ie,je,Pe.data);else if(y.isCompressedTexture)O.compressedTexSubImage2D(O.TEXTURE_2D,wt,zt,pe,Pe.width,Pe.height,Ie,Pe.data);else O.texSubImage2D(O.TEXTURE_2D,wt,zt,pe,Gt,Tt,Ie,je,Pe);if(At.pixelStorei(O.UNPACK_ROW_LENGTH,nn),At.pixelStorei(O.UNPACK_IMAGE_HEIGHT,ge),At.pixelStorei(O.UNPACK_SKIP_PIXELS,Fn),At.pixelStorei(O.UNPACK_SKIP_ROWS,sn),At.pixelStorei(O.UNPACK_SKIP_IMAGES,Ni),wt===0&&U.generateMipmaps===!0&&U.mipmapsAutoUpdate===!0)O.generateMipmap(Ht);At.unbindTexture()},this.initRenderTarget=function(y){if(Jt.get(y).__webglFramebuffer===void 0)ne.setupRenderTarget(y)},this.initTexture=function(y){if(y.isCubeTexture)ne.setTextureCube(y,0);else if(y.isData3DTexture)ne.setTexture3D(y,0);else if(y.isDataArrayTexture||y.isCompressedArrayTexture)ne.setTexture2DArray(y,0);else ne.setTexture2D(y,0);At.unbindTexture()},this.resetState=function(){Y=0,j=0,k=null,At.reset(),Mt.reset()},typeof __THREE_DEVTOOLS__<"u")__THREE_DEVTOOLS__.dispatchEvent(new CustomEvent("observe",{detail:this}))}get coordinateSystem(){return oc}get outputColorSpace(){return this._outputColorSpace}set outputColorSpace(t){this._outputColorSpace=t;let e=this.getContext();e.drawingBufferColorSpace=Se._getDrawingBufferColorSpace(t),e.unpackColorSpace=Se._getUnpackColorSpace()}}class Wc extends ls{constructor(){super(),this.name="RoomEnvironment",this.position.y=-3.5;let t=new qi;t.deleteAttribute("uv");let e=new $s({side:xn}),n=new $s,i=new Ks(16777215,900,28,2);i.position.set(.418,16.199,.3),this.add(i);let s=new Ze(t,e);s.position.set(-.757,13.219,.717),s.scale.set(31.713,28.305,28.591),this.add(s);let r=new hs(t,n,6),a=new cn;a.position.set(-10.906,2.009,1.846),a.rotation.set(0,-.195,0),a.scale.set(2.328,7.905,4.651),a.updateMatrix(),r.setMatrixAt(0,a.matrix),a.position.set(-5.607,-.754,-.758),a.rotation.set(0,.994,0),a.scale.set(1.97,1.534,3.955),a.updateMatrix(),r.setMatrixAt(1,a.matrix),a.position.set(6.167,.857,7.803),a.rotation.set(0,.561,0),a.scale.set(3.927,6.285,3.687),a.updateMatrix(),r.setMatrixAt(2,a.matrix),a.position.set(-2.017,.018,6.124),a.rotation.set(0,.333,0),a.scale.set(2.002,4.566,2.064),a.updateMatrix(),r.setMatrixAt(3,a.matrix),a.position.set(2.291,-.756,-2.621),a.rotation.set(0,-.286,0),a.scale.set(1.546,1.552,1.496),a.updateMatrix(),r.setMatrixAt(4,a.matrix),a.position.set(-2.193,-.369,-5.547),a.rotation.set(0,.516,0),a.scale.set(3.875,3.487,2.986),a.updateMatrix(),r.setMatrixAt(5,a.matrix),this.add(r);let o=new Ze(t,tr(50));o.position.set(-16.116,14.37,8.208),o.scale.set(.1,2.428,2.739),this.add(o);let l=new Ze(t,tr(50));l.position.set(-16.109,18.021,-8.207),l.scale.set(.1,2.425,2.751),this.add(l);let c=new Ze(t,tr(17));c.position.set(14.904,12.198,-1.832),c.scale.set(.15,4.265,6.331),this.add(c);let u=new Ze(t,tr(43));u.position.set(-.462,8.89,14.52),u.scale.set(4.38,5.441,.088),this.add(u);let d=new Ze(t,tr(20));d.position.set(3.235,11.486,-12.541),d.scale.set(2.5,2,.1),this.add(d);let h=new Ze(t,tr(100));h.position.set(0,20,0),h.scale.set(1,.1,1),this.add(h)}dispose(){let t=new Set;this.traverse((e)=>{if(e.isMesh)t.add(e.geometry),t.add(e.material)});for(let e of t)e.dispose()}}function tr(t){return new ja({color:0,emissive:16777215,emissiveIntensity:t})}function Qd(t,e=!1){let n=t[0].index!==null,i=new Set(Object.keys(t[0].attributes)),s=new Set(Object.keys(t[0].morphAttributes)),r={},a={},o=t[0].morphTargetsRelative,l=new pn;l.morphTargetsRelative=o;let c=0;for(let u=0;u<t.length;++u){let d=t[u],h=0,f=0;if(n!==(d.index!==null))return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed with geometry at index "+u+". All geometries must have compatible attributes; make sure index attribute exists among all geometries, or in none of them."),null;for(let g in d.attributes){if(!i.has(g))return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed with geometry at index "+u+'. All geometries must have compatible attributes; make sure "'+g+'" attribute exists among all geometries, or in none of them.'),null;if(r[g]===void 0)r[g]=[];r[g].push(d.attributes[g]),h++}if(h!==i.size)return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed with geometry at index "+u+". Make sure all geometries have the same number of attributes."),null;if(o!==d.morphTargetsRelative)return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed with geometry at index "+u+". .morphTargetsRelative must be consistent throughout all geometries."),null;for(let g in d.morphAttributes){if(!s.has(g))return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed with geometry at index "+u+".  .morphAttributes must be consistent throughout all geometries."),null;if(d.morphAttributes[g].length!==t[0].morphAttributes[g].length)return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed with geometry at index "+u+'. All geometries must have the same number of morph targets for the "'+g+'" morph attribute.'),null;if(a[g]===void 0)a[g]=[];a[g].push(d.morphAttributes[g]),f++}if(f!==s.size)return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed with geometry at index "+u+". Make sure all geometries have the same number of morph attributes."),null;if(e){let g;if(n)g=d.index.count;else if(d.attributes.position!==void 0)g=d.attributes.position.count;else return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed with geometry at index "+u+". The geometry must have either an index or a position attribute"),null;l.addGroup(c,g,u),c+=g}}if(n){let u=0,d=[];for(let h=0;h<t.length;++h){let f=t[h].index;for(let g=0;g<f.count;++g)d.push(f.getX(g)+u);u+=t[h].attributes.position.count}l.setIndex(d)}for(let u in r){let d=Kd(r[u]);if(!d)return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed while trying to merge the "+u+" attribute."),null;l.setAttribute(u,d)}for(let u in a){let d=a[u][0].length;if(d===0)continue;l.morphAttributes=l.morphAttributes||{},l.morphAttributes[u]=[];for(let h=0;h<d;++h){let f=[];for(let S=0;S<a[u].length;++S)f.push(a[u][S][h]);let g=Kd(f);if(!g)return console.error("THREE.BufferGeometryUtils: .mergeGeometries() failed while trying to merge the "+u+" morphAttribute."),null;l.morphAttributes[u].push(g)}}return l}function Kd(t){let e,n,i,s=-1,r=0;for(let c=0;c<t.length;++c){let u=t[c];if(e===void 0)e=u.array.constructor;if(e!==u.array.constructor)return console.error("THREE.BufferGeometryUtils: .mergeAttributes() failed. BufferAttribute.array must be of consistent array types across matching attributes."),null;if(n===void 0)n=u.itemSize;if(n!==u.itemSize)return console.error("THREE.BufferGeometryUtils: .mergeAttributes() failed. BufferAttribute.itemSize must be consistent across matching attributes."),null;if(i===void 0)i=u.normalized;if(i!==u.normalized)return console.error("THREE.BufferGeometryUtils: .mergeAttributes() failed. BufferAttribute.normalized must be consistent across matching attributes."),null;if(s===-1)s=u.gpuType;if(s!==u.gpuType)return console.error("THREE.BufferGeometryUtils: .mergeAttributes() failed. BufferAttribute.gpuType must be consistent across matching attributes."),null;r+=u.count*n}let a=new e(r),o=new Sn(a,n,i),l=0;for(let c=0;c<t.length;++c){let u=t[c];if(u.isInterleavedBufferAttribute){let d=l/n;for(let h=0,f=u.count;h<f;h++)for(let g=0;g<n;g++){let S=u.getComponent(h,g);o.setComponent(h+d,g,S)}}else a.set(u.array,l);l+=u.count*n}if(s!==void 0)o.gpuType=s;return o}var Xc=(t)=>typeof t==="number"&&t>0&&t<=1?t:0;function $x(){try{return localStorage.getItem("magpie.deck.sound")==="1"}catch{return!1}}function jd(t){try{localStorage.setItem("magpie.deck.sound",t?"1":"0")}catch{}}function Kx(){try{return Xc(parseFloat(localStorage.getItem("magpie.deck.volume")))||.5}catch{return .5}}function tf(t){try{localStorage.setItem("magpie.deck.volume",String(t))}catch{}}function ef({button:t,slider:e,prefsUrl:n}={}){let i=$x(),s=Kx(),r=null,a=null,o=null,l=null,c=-1e9,u=[];function d(){if(t)t.classList.toggle("on",i),t.setAttribute("aria-pressed",String(i));if(e){let M=i?Math.round(s*100):0;if(e.value!==String(M))e.value=String(M);e.style.setProperty("--at",M+"%"),e.setAttribute("aria-valuetext",M+"%")}if(o)o.gain.value=s*4}function h(){let M=window.AudioContext||window.webkitAudioContext;if(!M)return null;if(!r)try{r=new M;let P=r.createDynamicsCompressor();P.threshold.value=-16,P.knee.value=18,P.ratio.value=6,P.attack.value=.002,P.release.value=.08,a=r.createGain(),a.gain.value=.55,a.connect(P),o=r.createGain(),o.gain.value=s*4;let V=r.createDynamicsCompressor();V.threshold.value=-4,V.knee.value=0,V.ratio.value=20,V.attack.value=.001,V.release.value=.05,P.connect(o),o.connect(V),V.connect(r.destination);let N=Math.floor(r.sampleRate*2);l=r.createBuffer(1,N,r.sampleRate);let W=l.getChannelData(0),rt=0,I=0,Y=0;for(let j=0;j<N;j++){let k=Math.random()*2-1;rt=.997*rt+k*.029,I=.985*I+k*.032,Y=.95*Y+k*.048,W[j]=Math.max(-1,Math.min(1,(rt+I+Y)*1.15+k*.42))}}catch{return r=null,null}if(r.state==="suspended")r.resume().catch(()=>{});return r}function f(){if(i)h()}for(let M of["pointerdown","keydown","wheel"])addEventListener(M,f,{capture:!0,passive:!0});let g=(M,P=.07)=>M*(1+(Math.random()*2-1)*P);function S(M,P,V,{type:N="bandpass",f0:W=1600,f1:rt=2200,q:I=1.3,gain:Y=.2,attack:j=.004}={}){if(!l||!a)return;let k=M.createBufferSource();k.buffer=l;let J=Math.max(.01,l.duration-V-.05),nt=Math.random()*J,ot=M.createBiquadFilter();ot.type=N,ot.Q.setValueAtTime(I,P),ot.frequency.setValueAtTime(Math.max(80,g(W,.06)),P),ot.frequency.exponentialRampToValueAtTime(Math.max(80,g(rt,.06)),P+V);let pt=M.createGain(),Ft=Math.max(.001,g(Y,.08));pt.gain.setValueAtTime(1e-4,P),pt.gain.linearRampToValueAtTime(Ft,P+Math.min(j,V*.4)),pt.gain.exponentialRampToValueAtTime(1e-4,P+V),k.connect(ot),ot.connect(pt),pt.connect(a),k.start(P,nt,V+.015),k.stop(P+V+.02)}function p(M,P,V,{f0:N=420,f1:W=160,gain:rt=.14,lp:I=1400}={}){if(!a)return;let Y=M.createOscillator();Y.type="triangle",Y.frequency.setValueAtTime(Math.max(40,g(N,.06)),P),Y.frequency.exponentialRampToValueAtTime(Math.max(40,g(W,.06)),P+V);let j=M.createBiquadFilter();j.type="lowpass",j.frequency.setValueAtTime(I,P);let k=M.createGain(),J=Math.max(.001,g(rt,.08));k.gain.setValueAtTime(1e-4,P),k.gain.linearRampToValueAtTime(J,P+.0025),k.gain.exponentialRampToValueAtTime(1e-4,P+V),Y.connect(j),j.connect(k),k.connect(a),Y.start(P),Y.stop(P+V+.01)}function m(M,P){if(u.push({kind:M,detail:P||"",at:Math.round(performance.now())}),u.length>64)u.shift()}function T(M,P){if(!i)return!1;let V=performance.now();if(M==="page"){if(V-c<48)return!1;c=V}m(M,P);let N=h();if(!N)return!0;let W=N.currentTime+.002;switch(M){case"page":{if(P==="wheel")S(N,W,.036,{f0:2550,f1:1750,q:2.1,gain:.22,attack:.002}),p(N,W,.022,{f0:540,f1:240,gain:.13,lp:1800});else if(P==="spread")S(N,W,.058,{f0:1180,f1:1920,q:1.1,gain:.19,attack:.006}),p(N,W+.014,.024,{f0:320,f1:165,gain:.07,lp:1100});else if(P==="sky")S(N,W,.042,{f0:2150,f1:2800,q:1.5,gain:.12,attack:.004});else S(N,W,.048,{f0:1320,f1:2350,q:1.3,gain:.21,attack:.005}),S(N,W+.036,.046,{f0:1750,f1:1080,q:1.2,gain:.16,attack:.003}),p(N,W+.038,.028,{f0:340,f1:155,gain:.11,lp:1200});break}case"take":{S(N,W,.046,{f0:1450,f1:2650,q:1.4,gain:.24,attack:.004}),S(N,W+.022,.034,{f0:3100,f1:1950,q:2,gain:.18,attack:.002}),p(N,W+.02,.028,{f0:490,f1:235,gain:.16,lp:1700});break}case"flip":{S(N,W,.068,{f0:880,f1:2380,q:1.1,gain:.24,attack:.008}),S(N,W+.046,.072,{f0:2450,f1:960,q:1.15,gain:.21,attack:.005}),p(N,W+.04,.026,{f0:520,f1:230,gain:.16,lp:1850});break}case"drop":{S(N,W,.052,{f0:1850,f1:920,q:1,gain:.18,attack:.004}),S(N,W+.036,.042,{type:"lowpass",f0:1350,f1:520,q:.9,gain:.22,attack:.002}),p(N,W+.036,.036,{f0:250,f1:92,gain:.21,lp:950});break}case"spread":{let rt=P==="sky",I=rt?11:9,Y=W;for(let j=0;j<I;j++){let k=j/(I-1),J=(rt?1280:1150)+k*(rt?1750:1450),nt=.65+.35*Math.sin(k*Math.PI);if(S(N,Y,.042+k*.016,{f0:J,f1:J*1.24,q:1.55,gain:(rt?.15:.18)*nt,attack:.0025}),j%3===0)p(N,Y+.003,.02,{f0:360+k*210,f1:180+k*80,gain:.08*nt,lp:1400});Y+=(rt?.022:.019)+k*.012}break}case"fold":{let I=W;for(let Y=0;Y<6;Y++){let j=Y/5,k=2480-j*1250;S(N,I,.04,{f0:k,f1:k*.78,q:1.35,gain:.16*(.7+.3*j),attack:.003}),I+=.02+(1-j)*.008}S(N,I+.006,.048,{type:"lowpass",f0:1320,f1:480,q:.9,gain:.24,attack:.002}),p(N,I+.006,.04,{f0:290,f1:105,gain:.22,lp:1050});break}case"deal":{S(N,W,.16,{f0:980,f1:3100,q:1.15,gain:.25,attack:.01}),S(N,W+.09,.11,{f0:2900,f1:1100,q:1,gain:.18,attack:.006}),p(N,W+.01,.03,{f0:560,f1:250,gain:.17,lp:2e3});break}case"toggle":{S(N,W,.034,{f0:2050,f1:1500,q:1.7,gain:.17,attack:.002}),p(N,W,.022,{f0:420,f1:210,gain:.12,lp:1500});break}default:break}return!0}function w(){if(jd(i),tf(s),n&&window.fetch)fetch(n,{method:"POST",headers:{"content-type":"application/json"},body:JSON.stringify({deckSound:i,deckVolume:s}),keepalive:!0}).catch(()=>{})}let b=!1;function C(M,{save:P=!0,chime:V=!1}={}){if(i=!!M,d(),P)w();if(i&&V)h(),T("toggle")}function D(M,{save:P=!0,chime:V=!1}={}){if(Xc(M))s=M;C(M>0,{save:P,chime:V})}if(d(),e)e.addEventListener("input",()=>{b=!0,D(e.value/100,{save:!1})}),e.addEventListener("change",()=>D(e.value/100,{save:!0,chime:!0})),e.addEventListener("pointerup",()=>setTimeout(()=>e.blur()));if(t)t.addEventListener("click",(M)=>{if(b=!0,C(!i,{save:!0,chime:!0}),M.detail)t.blur()});let _=n&&window.fetch?fetch(n).then((M)=>M.ok?M.json():null).then((M)=>{if(!b&&M&&typeof M.deckSound==="boolean")i=M.deckSound,s=Xc(M.deckVolume)||s,jd(i),tf(s),d();return i}).catch(()=>i):Promise.resolve(i);return{enabled:()=>i,setEnabled:C,volume:()=>s,setVolume:D,play:T,ready:_,events:u}}var jt=(t,e,n)=>Math.min(n,Math.max(e,t)),De=(t,e,n)=>t+(e-t)*n,Qe=matchMedia("(prefers-reduced-motion: reduce)").matches;function Qx(t){let e=1779033703^t.length;for(let n=0;n<t.length;n++)e=Math.imul(e^t.charCodeAt(n),3432918353),e=e<<13|e>>>19;return()=>(e=Math.imul(e^e>>>16,2246822507),e=Math.imul(e^e>>>13,3266489909),((e^=e>>>16)>>>0)/4294967296)}var Zi=(t)=>document.querySelector(t),gs=JSON.parse(Zi("#dk-data").textContent),jx=Math.max(0,["en","zh","ja"].indexOf(gs.lang)),fo=Zi(".dk-modes"),nf=fo.querySelector(".dk-pill"),qc=Zi(".dk-read"),sf=Zi(".dk-acts");function uo(){let t=fo.querySelector('[aria-pressed="true"]');if(!t||!t.offsetWidth)return;nf.style.width=t.offsetWidth+"px",nf.style.transform=`translateX(${t.offsetLeft}px)`}var tv=(t)=>t===1?gs.builds[0]:gs.builds[1].replace("{n}",String(t)),Yi=ef({button:Zi(".dk-sound"),slider:Zi(".dk-vol input"),prefsUrl:gs.prefsUrl||""}),ho={mode(t){for(let e of fo.querySelectorAll("button"))e.setAttribute("aria-pressed",String(e.dataset.m===t));uo()},at(t){qc.querySelector(".dk-no").textContent="No. "+String(t.no).padStart(4,"0"),qc.querySelector(".dk-name").textContent=t.name,qc.querySelector(".dk-n").textContent=tv(t.n)},held(t){if(document.documentElement.classList.toggle("dk-held",!!t),t){let e=gs.cardPrefix||"/c/";sf.querySelector("a").href=`${e}${encodeURIComponent(t.id)}`}}};function Yc(){document.documentElement.classList.remove("dk-on")}async function ev(){if(!window.magpieCard)await new Promise((r)=>addEventListener("load",r,{once:!0}));let t=window.magpieCard,e=Zi("#dk-gl"),n;try{n=new Vc({canvas:e,antialias:!0,alpha:!0,powerPreference:"high-performance"})}catch(r){return Yc()}document.documentElement.classList.add("dk-on");for(let r of document.querySelectorAll(".dk-modes, .dk-tools, .dk-find, .dk-sound"))r.hidden=!1;let[i]=await Promise.all([fetch(gs.deckUrl||"/contributors/deck.json").then((r)=>r.ok?r.json():null).catch(()=>null),t.fonts]);if(!i||!i.length)return Yc();let s=nv(i,n,e,t);iv(s)}function nv(t,e,n,i){let s=t.length,r=(v)=>({role:v.t[jx]||v.t[0],since:gs.since}),a=(v)=>i.art(v,r(v)),o=1,l=.631,c=.038,u=.011,d=new Js;d.moveTo(-.462,-.3155),d.lineTo(.462,-.3155),d.quadraticCurveTo(.5,-.3155,.5,-.2775),d.lineTo(.5,.2775),d.quadraticCurveTo(.5,.3155,.462,.3155),d.lineTo(-.462,.3155),d.quadraticCurveTo(-.5,.3155,-.5,.2775),d.lineTo(-.5,-.2775),d.quadraticCurveTo(-.5,-.3155,-.462,-.3155);function h(v,A){let R=new Ur(d,6).toNonIndexed(),z=R.attributes.position,Z=R.attributes.uv;for(let ut=0;ut<z.count;ut++)Z.setXY(ut,z.getX(ut)/1+.5,z.getY(ut)/.631+.5);if(A)R.rotateY(Math.PI);return R.translate(0,0,v),R}let f=new Nr(d,{depth:.011,bevelEnabled:!1,curveSegments:6});f.translate(0,0,-.0055);let g=f.groups.find((v)=>v.materialIndex===1),S=new pn;for(let v of["position","normal","uv"]){let A=f.attributes[v],R=A.itemSize,z=new Float32Array(g.count*R);for(let Z=0;Z<g.count;Z++)for(let ut=0;ut<R;ut++)z[Z*R+ut]=A.array[(g.start+Z)*R+ut];S.setAttribute(v,new Sn(z,R))}let p=Qd([h(.0059,!1),h(-.0059,!0),S],!0);for(let v of Object.keys(p.attributes))if(!["position","normal","uv"].includes(v))p.deleteAttribute(v);e.setPixelRatio(Math.min(devicePixelRatio||1,2)),e.toneMapping=Mr,e.toneMappingExposure=1.05;let m=Math.min(8,e.capabilities.getMaxAnisotropy()),T=Math.min(4096,e.capabilities.maxTextureSize),w=2;for(;;){let v=Math.floor(T/w),A=Math.floor(v*.631);if(Math.ceil(2*s/w)*A<=T||w>=512)break;w+=2}let b=Math.floor(T/w),C=Math.floor(b*.631),D=Math.ceil(2*s/w),_=w/2,M=new cs(null,T,T);M.source.dataReady=!1,M.flipY=!0,M.magFilter=bn,M.minFilter=bn,M.generateMipmaps=!1,M.colorSpace=qs,M.anisotropy=m,M.needsUpdate=!0,e.initTexture(M);let P=document.createElement("canvas");P.width=T,P.height=C;let V=P.getContext("2d"),N=new Zs(P),W=new Uint8Array(D),rt={row:-1,k:0},I=new bt,Y=new ls,j=new Qs(e);Y.environment=j.fromScene(new Wc,.04).texture,j.dispose();let k=.42;Y.environmentIntensity=k,Y.fog=new Rr(394759,3.2,9);let J=new Mn(34,1,.05,60),nt=new Ks(16777215,1.6,0,1.2),ot=new io(16777215,.15);for(let v of[nt,ot])v.layers.enableAll(),Y.add(v);let pt=(v)=>new ae(v).toArray().map((A)=>A.toFixed(4)).join(", "),Ft=(v)=>new ae().setRGB(...i.EDITION[v].core.map((A)=>A/255),qs).getHex(),ct=Object.keys(i.EDITION),mt=ct.map(Ft),Bt=new Wn(new Float32Array(s*4),4),$t=new Wn(new Float32Array(s).map((v,A)=>ct.indexOf(i.editionOf(t[A]))),1),Yt=new Wn(new Float32Array(s).fill(1),1);Yt.setUsage(ka);for(let v=0;v<s;v++){let A=2*v,R=2*v+1;Bt.setXYZW(v,A%w,Math.floor(A/w),R%w,Math.floor(R/w))}p.setAttribute("aCell",Bt),p.setAttribute("aShade",Yt),p.setAttribute("aEd",$t);let Ut=new bt(T/b,T/C),xe=new bt(1.5/b,1.5/C);function le(v,A){v.onBeforeCompile=(R)=>{if(R.uniforms.uGrid={value:Ut},R.uniforms.uInset={value:xe},R.vertexShader=R.vertexShader.replace("#include <common>",`#include <common>
attribute vec4 aCell;
attribute float aShade;
attribute float aEd;
varying float vShade;
varying float vEd;
uniform vec2 uGrid;
uniform vec2 uInset;`).replace("#include <uv_vertex>",`#include <uv_vertex>
vShade = aShade;
vEd = aEd;`+(A?`
#ifdef USE_MAP
vMapUv = (aCell.${A} + uInset + vMapUv * (1.0 - 2.0 * uInset)) / uGrid;
#endif`:"")),R.fragmentShader=R.fragmentShader.replace("#include <common>",`#include <common>
varying float vShade;
varying float vEd;`).replace("#include <dithering_fragment>",`gl_FragColor.rgb *= vShade;
#include <dithering_fragment>`),!A)R.fragmentShader=R.fragmentShader.replace("vec4 diffuseColor = vec4( diffuse, opacity );",`vec4 diffuseColor = vec4( ${mt.map((z,Z)=>(Z<mt.length-1?`vEd < ${Z}.5 ? `:"")+`vec3(${pt(z)})`).join(" : ")}, opacity );`)},v.customProgramCacheKey=()=>"deck-"+A}let Kt=(v)=>new Fr({map:v,roughness:1,metalness:0,specularIntensity:0,toneMapped:!1}),de=Kt(M),dt=Kt(M),vt=new Fr({color:mt[0],metalness:0,roughness:.6});le(de,"xy"),le(dt,"zw"),le(vt,"");let St=new hs(p,[de,dt,vt],s);St.instanceMatrix.setUsage(ka),St.frustumCulled=!1,Y.add(St);let Nt=1,gt=-1,Vt=p.clone();Vt.setAttribute("aCell",new Wn(new Float32Array(4),4)),Vt.setAttribute("aShade",new Wn(new Float32Array(1),1)),Vt.setAttribute("aEd",new Wn(new Float32Array(1),1));let Ot=new hs(Vt,[de,dt,vt],1);Ot.frustumCulled=!1,Ot.layers.set(Nt),Ot.visible=!1,Y.add(Ot);let Qt=new Map,he=28,Ae=he*512*512+8388608,O=0;function $e(v,A){let R=a(t[v]),z=Math.round(A*R.H/R.W),Z=A/R.W,ut=Qt.get(v),xt=ut?ut.g:[0,0],Pt=null,Zt=[0,1].map((Me)=>{let Le=document.createElement("canvas");Le.width=A,Le.height=z;let we=Le.getContext("2d");if(we.setTransform(Z,0,0,Z,0,0),Me)R.back(we);else Pt=we,R.front(we,!1,xt);let Ue=new Zs(Le);return Ue.colorSpace=qs,Ue.anisotropy=m,Ue});if(ut){Qt.delete(v),O-=ut.w*ut.w;for(let Me of ut.tex)Me.dispose()}Qt.set(v,{w:A,tex:Zt,a:R,x:Pt,g:xt,lit:[xt[0],xt[1]]}),O+=A*A;for(let Me=Qt.size;(Qt.size>he||O>Ae)&&Me>0;Me--){let[Le,we]=Qt.entries().next().value;if(Qt.delete(Le),q.some((Ue)=>Ue.userData.i===Le)){Qt.set(Le,we);continue}O-=we.w*we.w;for(let Ue of we.tex)Ue.dispose()}}let se=[Math.PI/20,7*Math.PI/180],He=0;function At(v,A){if(A[0]=A[1]=0,Qe||ye&&X.held<0)return;if(v===X.held){let R=Te.set(0,0,1).applyQuaternion(mn.copy(J.quaternion).invert().multiply(ft[v]));if(R.z>0)A[0]=jt(2*R.x,-.6,.6),A[1]=jt(-2*R.y,-.6,.6)}else if(v===X.hover){let R=Of(v);if(R)A[0]=2*Math.sin(R.x*se[0]),A[1]=2*Math.sin(R.y*se[1])}}let Ce=(v)=>!!ye&&v-ye.t<120&&(!ye.moved||Math.hypot(ye.vx,ye.vy)>.3),Jt=[0,0];function ne(v,A,R){let z=null,Z=0;for(let xt of q){let Pt=xt.userData.i>=0&&xt.visible?Qt.get(xt.userData.i):null;if(!Pt)continue;if(!et.on){At(xt.userData.i,Jt);let Me=1-Math.exp(-A*15),Le=Math.hypot(Jt[0]-Pt.g[0],Jt[1]-Pt.g[1])<.004;for(let we of[0,1])Pt.g[we]=Le?Jt[we]:De(Pt.g[we],Jt[we],Me)}let Zt=Math.hypot(Pt.g[0]-Pt.lit[0],Pt.g[1]-Pt.lit[1]);if(Zt>Z)Z=Zt,z=Pt}if(!z||R||v<He||Ce(v))return;let ut=performance.now();z.x.clearRect(0,0,z.a.W,z.a.H),z.a.front(z.x,!1,z.g),z.lit=[z.g[0],z.g[1]],z.tex[0].needsUpdate=!0,e.initTexture(z.tex[0]),He=v+3*(performance.now()-ut),X.relit=(X.relit||0)+1}let Ve=p.clone();Ve.deleteAttribute("aCell"),Ve.deleteAttribute("aShade");let E=new cs(new Uint8Array([13,13,15,255]),1,1);E.needsUpdate=!0;let x=12,q=Array.from({length:x},()=>{let v=new Ze(Ve,[Kt(E),Kt(E),vt.clone()]);return v.material[2].onBeforeCompile=()=>{},v.material[2].customProgramCacheKey=()=>"rim",v.matrixAutoUpdate=!1,v.visible=!1,v.userData.i=-1,Y.add(v),v}),K=t.map(()=>new B(0,-3,-2)),ht=t.map(()=>new B),ft=t.map(()=>new Ke().setFromEuler(new Un(-Math.PI/2,0,0))),it=new Float32Array(s).fill(1),tt=new Float32Array(s).fill(0),at=new Float32Array(s).fill(1),yt=new Float32Array(s),L=new Uint8Array(s),lt=new Float32Array(s),st=t.map(()=>new B),_t=t.map(()=>new Ke),Mt=new Float32Array(s),Et=new Uint8Array(s),Wt=new Float32Array(s),kt=new Uint8Array(s),It=new Float32Array(s).fill(1/0),qt=new Uint8Array(s),ce=.13,Rt=0,Ee=-1,Be=1,yn=-1,ri=t.map((v)=>{let A=Qx(v.id);return[A()*2-1,A()*2-1,A()*2-1]}),X={mode:"book",f:0,ft:0,fv:0,held:-1,hover:-1,t:0,narrow:!1,aspect:1,solo:!1,hand:0,deal:null},ai=new Un,mn=new Ke,oi=new Ke,Te=new B,Jn=new B,hn=new Re,Ct={p:new B,q:new Ke,s:1,sh:1,th:1},_s=(v,A,R)=>Ct.q.setFromEuler(ai.set(v,A,R)),Hr=new B(1,0,0),Li=new B(0,0,1),ve={p:new B(0,.4,3),at:new B,pt:new B(0,.4,3),att:new B,fov:34,fovt:34,fogt:[3.2,9]},xs=2.75,Vr=jt(.34*Math.sqrt(300/s),.06,.34),vs={book:{cam(v){return v?[[0,2.45,1.3],[0,0,.1],40,[2.6,6]]:[[0,1.62,.92],[0,0,.05],38,[2.4,5]]},at(v){let A=X.narrow,R=A?.36:.58,ut=1+1.6*(1-Be),xt=jt(X.f-v,0,1),Pt=xt>=1?X.f-1-v:v-X.f,Zt=1-jt(Pt,0,1),Me=(36-jt(Pt,0,36))*.0042*ut+.0034*Zt,Le=xt*Math.PI,we=(1-Math.sin(Le))*jt(Pt-3,0,9)/9,Ue=mn.setFromEuler(ai.set(-Math.PI/2,0,ri[v][2]*.035*we)),un=Math.min(1,xt*8,(1-xt)*8),Ge=Math.max(Me,.1512*ut*un)+R*Math.sin(Le);if(Ct.th=De(De(.38181818181818183,1,Zt),1,jt(un,0,1)),A){let Kn=.5*Math.abs(Math.sin(xt*Math.PI))+.3155*Math.abs(Math.cos(xt*Math.PI)),dn=R+Kn-.3155;if(Ct.p.set(ri[v][0]*.008*we,Ge+(dn-R)*Math.sin(Le),dn*Math.cos(Le)),Ct.q.setFromAxisAngle(Hr,-Le).multiply(Ue),xt>0)Ct.q.multiply(oi.setFromAxisAngle(Li,xt*Math.PI))}else Ct.p.set(R*Math.cos(Le)+ri[v][0]*.008*we,Ge,ri[v][1]*.008*we),Ct.q.setFromAxisAngle(Li,Le).multiply(Ue);Ct.s=jt(37-Pt,1e-4,1),Ct.sh=Pt>12?.5:1},rank(v){let A=jt(X.f-v,0,1),R=A>=1?X.f-1-v:v-X.f;return A>0&&A<1?41:40-jt(R,0,40)}},wheel:{cam(v){return v?[[.55,.9,3.3],[0,.2,0],36,[2.8,6]]:[[1.25,.72,2.5],[.05,.2,0],34,[2.4,5]]},at(v){let A=v-X.f,R=A>=0?-jt(Math.min(A,1)*.16+Math.max(A-1,0)*.1,0,1.8):jt(Math.min(-A,1)*.95+Math.max(-A-1,0)*.06,0,1.75),z=.4355;Ct.p.set(0,Math.cos(R)*.4355-.25,Math.sin(R)*.4355),_s(R,0,0),Ct.s=Math.abs(A)>18?1e-4:1,Ct.sh=1-jt((Math.abs(A)-6)/14,0,.6)}},spread:{cam(v){return v?[[0,2.3,2.7],[0,0,.15],40,[2.8,6.5]]:[[0,1.55,2.2],[0,0,.12],34,[2.4,6]]},at(v){let A=v-X.f,R=Math.abs(A),z=X.narrow?.085:.11,Z=Math.sign(A)*(Math.min(R,1)*.42+Math.max(R-1,0)*z)*De(.1,1,Be),ut=Math.max(0,1-R),xt=ut*.62,Pt=Math.max(ut*.16,.3155*Math.sin(xt)+.0143*Math.min(1,ut*6));Ct.p.set(Z,-6e-4*A+Pt,-Z*Z*.09+ut*.3),_s(-Math.PI/2+xt,0,-Z*.18),Ct.s=R>60?1e-4:1,Ct.sh=1-jt((R-8)/30,0,.7)},rank(){return 0}},sky:{cam(v){return v?[[0,7.4,6.6],[0,0,.3],44,[6,15]]:[[0,4.1,3.9],[0,-.2,.3],40,[4,10]]},at(v){let A=xs*Math.sqrt((v+.6)/s)*(X.narrow?.9:1),R=v*2.39996323+X.t*.035+X.f*.04;Ct.p.set(Math.cos(R)*A,Math.sin(v*.7+X.t*.6)*.03,Math.sin(R)*A),_s(-.95,0,ri[v][2]*.18),Ct.s=Vr,Ct.sh=1},rank(v){return Math.sqrt((v+.6)/s)*35}}},En=new Float32Array(s*9),Tn=[],Cn=[],y=3e-4,U=.05;function Q(v){let{x:A,y:R,z,w:Z}=ft[v],ut=v*9;En[ut]=1-2*(R*R+z*z),En[ut+1]=2*(A*R+Z*z),En[ut+2]=2*(A*z-Z*R),En[ut+3]=2*(A*R-Z*z),En[ut+4]=1-2*(A*A+z*z),En[ut+5]=2*(R*z+Z*A),En[ut+6]=2*(A*z+Z*R),En[ut+7]=2*(R*z-Z*A),En[ut+8]=1-2*(A*A+R*R)}let G=0,H=0,wt=0,Gt=0,Tt=0,Lt=0,Xt=0,re=0,fe=0,zt=0,pe=0,We=0,Pe=0;function Ie(v,A,R){let z=Math.hypot(v,A,R);if(z<1e-6)return!0;v/=z,A/=z,R/=z;let Z=En,ut=wt*Math.abs(Z[G]*v+Z[G+1]*A+Z[G+2]*R)+Gt*Math.abs(Z[G+3]*v+Z[G+4]*A+Z[G+5]*R)+y*Math.abs(Z[G+6]*v+Z[G+7]*A+Z[G+8]*R),xt=Tt*Math.abs(Z[H]*v+Z[H+1]*A+Z[H+2]*R)+Lt*Math.abs(Z[H+3]*v+Z[H+4]*A+Z[H+5]*R)+y*Math.abs(Z[H+6]*v+Z[H+7]*A+Z[H+8]*R),Pt=Xt*v+re*A+fe*R,Zt=ut+xt-Math.abs(Pt);if(Zt<=0)return!1;if(Zt<zt){zt=Zt;let Me=Pt<0?-1:1;pe=v*Me,We=A*Me,Pe=R*Me}return!0}function je(v,A){G=v*9,H=A*9;let R=En,z=R[G+7]*R[H+8]-R[G+8]*R[H+7],Z=R[G+8]*R[H+6]-R[G+6]*R[H+8],ut=R[G+6]*R[H+7]-R[G+7]*R[H+6];if(z*z+Z*Z+ut*ut<U*U)return-1;wt=.5*it[v],Gt=.3155*it[v],Tt=.5*it[A],Lt=.3155*it[A],Xt=K[A].x-K[v].x,re=K[A].y-K[v].y,fe=K[A].z-K[v].z,zt=1/0;for(let xt=0;xt<9;xt+=3)if(!Ie(R[G+xt],R[G+xt+1],R[G+xt+2])||!Ie(R[H+xt],R[H+xt+1],R[H+xt+2]))return-1;for(let xt=0;xt<9;xt+=3)for(let Pt=0;Pt<9;Pt+=3){let Zt=R[G+xt],Me=R[G+xt+1],Le=R[G+xt+2],we=R[H+Pt],Ue=R[H+Pt+1],un=R[H+Pt+2];if(!Ie(Me*un-Le*Ue,Le*we-Zt*un,Zt*Ue-Me*we))return-1}return zt}function Ht(v){Q(v);for(let A=0;A<s;A++){if(A===v||it[A]<=.02||K[v].distanceToSquared(K[A])>(.6*(it[v]+it[A])+.02)**2)continue;if(Q(A),je(v,A)>=0)return!1}return!0}let nn=.05,ge=new Float32Array(s*3),Fn=new Float32Array(s),sn=new Float32Array(s),Ni=new Float32Array(s);function li(){Tn.length=0;let v=!1;for(let A=0;A<s;A++)if(it[A]>.02&&A!==gt&&!qt[A]){if(Tn.push(A),!L[A])v=!0}if(!v)return;for(let A of Tn)Q(A);for(let A=0;;A++){for(let z of Tn)ge[z*3]=K[z].x,ge[z*3+1]=K[z].y,ge[z*3+2]=K[z].z;if(xi(),A===4||Cn.length===0)break;be();let R=0;for(let z of Tn)R=Math.max(R,(K[z].x-ge[z*3])**2+(K[z].y-ge[z*3+1])**2+(K[z].z-ge[z*3+2])**2);if(R<(nn/2)**2)break}if(Cn.length)rn()}function xi(){let v=nn*.5;for(let z=0;z<Tn.length;z++){let Z=Tn[z],ut=.6*it[Z]+.01,xt=K[Z].x;Ni[Z]=ut,Fn[Z]=xt-ut-v,sn[Z]=xt+ut+v}Tn.sort((z,Z)=>Fn[z]-Fn[Z]),Cn.length=0;let A=En,R=U*U;for(let z=0;z<Tn.length;z++){let Z=Tn[z],ut=sn[Z],xt=Ni[Z],Pt=K[Z].x,Zt=K[Z].y,Me=K[Z].z,Le=L[Z],we=Z*9,Ue=A[we+6],un=A[we+7],Ge=A[we+8];for(let Kn=z+1;Kn<Tn.length;Kn++){let dn=Tn[Kn];if(Fn[dn]>ut)break;if(Le&&L[dn])continue;let $i=dn*9,hi=A[$i+6],Bn=A[$i+7],ui=A[$i+8],Xe=un*ui-Ge*Bn,Ln=Ge*hi-Ue*ui,Qn=Ue*Bn-un*hi;if(Xe*Xe+Ln*Ln+Qn*Qn<R)continue;let zn=xt+Ni[dn]+nn,kn=K[dn].y-Zt;if(kn>zn||kn<-zn)continue;let jn=K[dn].z-Me;if(jn>zn||jn<-zn)continue;let F=K[dn].x-Pt;if(F*F+kn*kn+jn*jn>zn*zn)continue;Cn.push(Z,dn)}}}function be(){for(let v=0;v<6;v++){let A=!1;for(let R=0;R<Cn.length;R+=2){let z=Cn[R],Z=Cn[R+1],ut=je(z,Z);if(ut<0)continue;A=!0;let xt=L[z]?0:1,Pt=L[Z]?0:1;if(xt&&Pt)if(K[z].distanceToSquared(st[z])<K[Z].distanceToSquared(st[Z]))xt=0;else Pt=0;let Zt=ut+4e-4;if(Te.set(pe,We,Pe),xt){K[z].addScaledVector(Te,-Zt);let Me=ht[z].dot(Te);if(Me>0)ht[z].addScaledVector(Te,-Me)}if(Pt){K[Z].addScaledVector(Te,Zt);let Me=ht[Z].dot(Te);if(Me<0)ht[Z].addScaledVector(Te,-Me)}}if(!A)break}}function rn(){for(let v=0;v<Cn.length;v+=2){let A=Cn[v],R=Cn[v+1];if(it[A]<=.02||it[R]<=.02)continue;while(je(A,R)>=0){let z=L[A]?R:L[R]?A:it[A]<it[R]?A:R;if(it[z]*=.8,!L[z]&&z!==X.held&&it[z]<Mt[z]*.5)kt[z]=1;if(it[z]<=.02){it[z]=0;break}}}}function In(v,A,R){if(R.set(0,1,0),v==="wheel")R.applyQuaternion(A);return R}let ze=(v,A)=>(v==="wheel"?.7:.62)*Math.max(A,.1),ie={q:new Ke,w:new bt,flip:0,ft:0,lean:new bt},On=()=>X.narrow?1.55:1.45,er=()=>X.narrow?.06:.04;function rf(){let v=Te.copy(ve.at).sub(J.position).normalize(),A=On();Ct.p.copy(J.position).addScaledVector(v,A),Ct.p.addScaledVector(Te.set(0,1,0).applyQuaternion(J.quaternion),er()),Ct.q.copy(J.quaternion).multiply(mn.setFromEuler(ai.set(ie.lean.y,ie.lean.x,0))).multiply(ie.q).multiply(mn.setFromAxisAngle(Te.set(0,1,0),ie.flip*Math.PI));let R=2*A*Math.tan(J.fov*Math.PI/360),z=R*J.aspect;Ct.s=Math.min(.9,z*.84/1,R*.5/.631),Ct.sh=.84}let ke=()=>new B,et={on:!1,t0:0,side:1,s:1,fov0:34,fov1:30,dist:1,n:0,X:null,Y:null,Z:null,spin:0,turns:0,lean:0,reach:0,land:1,end:4,kick:0,OFF:ke(),right:ke(),P0:ke(),Q0:new Ke,A0:ke(),Qb:new Ke,nz:ke(),C:ke(),dir:ke(),at:ke(),fh:ke(),lx:.5,env:1,hi:0},$n={t:-1,p:ke(),at:ke(),fov:34},Pn=new B(0,1,0),af=new B(1,0,0),of=new B(0,0,1),lf=.15,cf=.9,Wr=.3,Xr=4.6,hf=1.2,ci=.004166666666666667,Zc=5,uf=46,df=1.5,Jc=.11,$c=.025,ff=.02,pf=3.2,Kc=1.4,mf=.7,gf=.06,_f=12,Qc=16,xf=.7,vf=.1,yf=.5,Mf=.9,Sf=.3,bf=.1,Ef=.28,jc=.5,th=.12,Tf=.07,ys=(v)=>1-(1-v)**3,po=(v)=>v<.5?8*v**4:1-(-2*v+2)**4/2,wf=(v,A,R,z,Z)=>v.copy(A).multiplyScalar((1-Z)**2).addScaledVector(R,2*Z*(1-Z)).addScaledVector(z,Z*Z);function nr(v,A){let R=jt(v,0,et.land)/ci,z=Math.min(Math.floor(R),et.n-2),Z=R-z;return A.set(De(et.X[z],et.X[z+1],Z),De(et.Y[z],et.Y[z+1],Z),De(et.Z[z],et.Z[z+1],Z))}function Af(v){let A=jt(v,0,et.land)/ci,R=Math.min(Math.floor(A),et.n-2);return De(et.R[R],et.R[R+1],A-R)}let mo=(v)=>v.copy(et.Qb).multiply(mn.setFromAxisAngle(af,-bf)).multiply(mn.setFromAxisAngle(of,et.side*Tf));function go(v,A){let R=X.held;if(R<0||Qe)return;let z=ke().subVectors(ve.at,J.position).normalize(),Z=ke().set(1,0,0).applyQuaternion(J.quaternion),ut=z.clone().setY(0);if(ut.lengthSq()<1e-4)ut.set(0,1,0).applyQuaternion(J.quaternion).setY(0);ut.normalize();let xt=ke().crossVectors(ut,Pn).normalize();et.on=!0,et.t0=X.t,et.side=v>=0?1:-1,et.s=it[R],et.A0.copy(ve.at),et.P0.copy(K[R]),et.Q0.copy(ft[R]),et.right.copy(Z),et.OFF.copy(J.position).sub(K[R]),et.fh.copy(ut);let Pt=(n.clientHeight||innerHeight)/(2*et.OFF.length()*Math.tan(J.fov*Math.PI/360)),Zt=v*1e3/Pt,Me=-A*1e3/Pt;Zt*=Zc,Me*=Zc;let Le=Math.hypot(Zt,Me),we=Math.min(1,uf/(Le||1));Zt*=we,Me*=we;let Ue=Le*we,un=ke().addScaledVector(xt,Zt).addScaledVector(Pn,Math.max(pf,Me*.8)).addScaledVector(ut,Math.max(Me,0)*.9),Ge=et.P0.clone(),Kn=ke(),dn=ke(),$i=ff*-et.side*(4+Math.min(Ue,8)),hi=Math.ceil(12/ci);et.X=new Float32Array(hi),et.Y=new Float32Array(hi),et.Z=new Float32Array(hi);let Bn=et.R=new Float64Array(hi),ui=Di?jt(.3*jr,12,2*Qc):jt(.2*jr,12,24),Xe=0,Ln=-1,Qn=Math.min(jt(10+Ue/4,_f,Qc),ui),zn=0;for(;Xe<hi-1;Xe++){if(et.X[Xe]=Ge.x,et.Y[Xe]=Ge.y,et.Z[Xe]=Ge.z,Bn[Xe]=zn,Ln<0&&un.y<0)Ln=0;let Oe=Ln<0?0:ys(jt(Ln/mf,0,1)),An=un.length();if(Oe>=1&&An<gf)break;if(Kn.set(0,-df*(1-Oe),0).addScaledVector(un,-(Jc+$c*An+Kc*Oe)).add(dn.crossVectors(Pn,un).multiplyScalar($i*(1-Oe))),un.addScaledVector(Kn,ci),Ge.addScaledVector(un,ci),Qn-=xf*(Jc+$c*An+Kc*Oe)*Qn*ci,zn+=Qn*ci,Ln>=0)Ln+=ci}et.X[Xe]=Ge.x,et.Y[Xe]=Ge.y,et.Z[Xe]=Ge.z,Bn[Xe]=zn,et.n=Xe+1,et.land=Xe*ci,et.C.copy(Ge),et.reach=et.C.distanceTo(et.P0);let kn=et.land;for(let Oe=0;Oe<=Xe;Oe++)Bn[Oe]-=Qn*(Oe*ci)**2/(2*kn||1);et.turns=jt(Math.round(Bn[Xe]),4,120);for(let Oe=0;Oe<=Xe;Oe++)Bn[Oe]/=Bn[Xe]||1;et.spin=-et.side*et.turns*2*Math.PI,et.lean=Math.min(1,Ue/3),et.nz.copy(ut).negate().applyAxisAngle(Pn,-et.side*(jc-Ef)),hn.makeBasis(dn.crossVectors(Pn,et.nz),Pn,et.nz),et.Qb.setFromRotationMatrix(hn),et.fov0=J.fov,et.fov1=J.fov*.78;let jn=Math.tan(et.fov1*Math.PI/360),[F,Je]=J.aspect<1?[.86,.8]:[.8,.62];et.dist=Math.max(1*et.s/(F*2*jn*J.aspect),.631*et.s/(Je*2*jn)),et.dir.copy(ut).negate().applyAxisAngle(Pn,-et.side*jc).multiplyScalar(Math.cos(th)).addScaledVector(Pn,-Math.sin(th)),et.end=et.land+Wr+Xr+hf,Uf(),X.deal={t0:X.t,speed:Ue,reach:et.reach,land:et.land,turns:et.turns,wait:Wr,orbit:Xr,at:et.C.toArray(),from:et.P0.toArray()},document.documentElement.classList.add("dk-deal"),Yi.play("deal")}function _o(){if(!et.on)return;et.on=!1,X.deal=null,$n.t=X.t,$n.p.copy(J.position),$n.at.copy(et.at),$n.fov=J.fov,ie.q.identity(),ie.w.set(0,0),document.documentElement.classList.remove("dk-deal")}function qr(v,A,R){if(v<et.land){nr(v,A);let Z=jt(v/et.land,0,1),ut=po(jt((Z-.4)/.6,0,1)),xt=.8*et.lean*ys(jt(v/.2,0,1))*(1-ut);R.copy(et.Q0).slerp(mo(oi),ut).multiply(mn.setFromEuler(ai.set(xt,0,et.spin*Af(v))));return}let z=v-et.land;A.copy(et.C),mo(R).premultiply(mn.setFromAxisAngle(Pn,et.side*.06*Math.exp(-5*z)*Math.max(0,1-z)*Math.sin(16*z)))}let me={a:ke(),b:ke(),k:ke(),p:ke(),d:ke(),h:ke(),o:ke(),q:new Ke};function eh(v,A,R){return nr(v,me.k),nr(v-.02,me.p),Math.min(R,.02*A/Math.max(.001,me.k.distanceTo(me.p)))}function Rf(v,A){let R=eh(v,yf,vf);if(nr(v-R,A),nr(v-R+.1,me.h).sub(A).setY(0),me.h.lengthSq()<1e-8)me.h.copy(et.fh);me.h.normalize();let z=Math.hypot(et.OFF.x,et.OFF.z),Z=po(jt(v/Mf,0,1));return me.o.copy(me.h).negate().addScaledVector(me.d.crossVectors(me.h,Pn),et.side*Sf).setLength(z),me.o.lerp(me.d.copy(et.OFF).setY(0),1-Z).setLength(z),A.add(me.o).addScaledVector(Pn,et.OFF.y)}let Cf=(v)=>{let A=jt((v-et.land-Wr)/Xr,0,1);return[(1-Math.cos(Math.PI*A))/2,A]};function If(v){let A=et.land,R=A-Math.min(cf,.45*A),z=v-A,Z=po(jt((v-R)/(A+.05-R),0,1)),[ut,xt]=Cf(v);if(Rf(v,me.a),me.d.copy(et.dir).applyAxisAngle(Pn,et.side*2*Math.PI*ut),me.b.copy(et.C).addScaledVector(me.d,et.dist).addScaledVector(Pn,.3*et.dist*Math.sin(Math.PI*xt)**2),me.k.copy(me.a).add(me.b).multiplyScalar(.5).addScaledVector(et.right,-et.side*.45*et.dist),wf(J.position,me.a,me.k,me.b,Z),qr(v-eh(v,.15,.04)*(1-Z),me.p,me.q),et.at.copy(et.A0).lerp(me.p,ys(jt(v/.18,0,1))),et.kick=z>0?(1-Math.exp(-z/.025))*Math.exp(-z/.22):0,z>0&&z<.8)me.k.set(Math.sin(z*75),.7*Math.sin(z*94+1.3),0).multiplyScalar(.012*et.dist*Math.exp(-7*z)).applyQuaternion(J.quaternion),J.position.add(me.k),et.at.add(me.k);J.lookAt(et.at);let Pt=De(et.fov0,et.fov1,Z)*(1-.06*et.kick);if(Math.abs(J.fov-Pt)>.01)J.fov=Pt,J.updateProjectionMatrix();et.lx=De(1.25,-.2,jt((z+.15)/1.8,0,1)),me.h.set(0,0,1).applyQuaternion(me.q),me.o.subVectors(me.p,J.position).normalize();let Zt=jt((me.o.y-2*me.o.dot(me.h)*me.h.y-.05)/.17,0,1);et.env=1-(1-lf)*Z*Zt*Zt*(3-2*Zt),et.hi=Z}function Pf(v){qr(v,Ct.p,Ct.q),Ct.s=et.s,Ct.sh=1}let Lf=new Dr(.97,1,96),Nf=[0,1].map(()=>{let v=new Ze(Lf,new Ir({color:16777215,transparent:!0,opacity:0,blending:Hs,depthWrite:!1,side:Xn,fog:!1}));return v.layers.set(Nt),v.visible=!1,v.renderOrder=2,v.frustumCulled=!1,Y.add(v),v}),nh=1600,Yr=new pn;Yr.setAttribute("position",new Sn(new Float32Array(nh*3),3));let Df=(()=>{let v=document.createElement("canvas");v.width=v.height=32;let A=v.getContext("2d"),R=A.createRadialGradient(16,16,0,16,16,16);return R.addColorStop(0,"rgba(255,255,255,1)"),R.addColorStop(.35,"rgba(255,255,255,0.5)"),R.addColorStop(1,"rgba(255,255,255,0)"),A.fillStyle=R,A.fillRect(0,0,32,32),new Zs(v)})(),ir=new Xa(Yr,new Pr({color:13158604,map:Df,size:.03,transparent:!0,opacity:0,blending:Hs,depthWrite:!1}));ir.visible=!1,ir.frustumCulled=!1,Y.add(ir);function Uf(){let v=Yr.attributes.position.array;for(let A=0;A<nh;A++){let R=Math.min(1,Math.random()*1.3),z=Math.min(et.n-1,Math.floor(R*(et.n-1))),Z=.4+2*Math.sqrt(Math.random()),ut=Math.random()*2*Math.PI;v[A*3]=et.X[z]+Z*Math.cos(ut),v[A*3+1]=et.Y[z]+(Math.random()-.5)*2.2,v[A*3+2]=et.Z[z]+Z*Math.sin(ut)}Yr.attributes.position.needsUpdate=!0}function ih(v){let A=v-et.land,R=et.on?.8*ys(jt(v/.3,0,1))*De(1,.6,jt(A/.6,0,1))*(1-jt((A-Wr-Xr)/.8,0,1)):0;ir.visible=R>.003,ir.material.opacity=R;for(let z=0;z<2;z++){let Z=Nf[z],ut=(A-z*.09)/(1-z*.2);if(Z.visible=et.on&&ut>0&&ut<1,!Z.visible)continue;let xt=De(.62,z?1.3:1.9,ys(ut))*1*et.s;mo(Z.quaternion),Z.position.copy(et.C).addScaledVector(Te.set(0,0,-1).applyQuaternion(Z.quaternion),.01*et.s),Z.scale.set(xt,xt,1),Z.material.opacity=(z?.14:.26)*(1-ut)**2}}let Ff={book:[2.25,1.05],wheel:[1.3,1.05],spread:[2.2,1.04],sky:[xs*2.5,xs*2*.8]};function sh(){let v=X.mode,[A,R,z,Z]=vs[v].cam(X.narrow);ve.att.set(...R),ve.fovt=z;let ut=new B(...A).sub(ve.att),xt=ut.length(),Pt=Ff[v][X.narrow?1:0]/2/.9/(Math.tan(z*Math.PI/360)*X.aspect),Zt=Math.max(1,Pt/xt);ve.pt.copy(ve.att).addScaledVector(ut,Zt),ve.fogt=[Z[0]*Zt,Z[1]*Zt]}function Zr(v,A){if(!vs[v]||v===X.mode&&!A)return;let R=X.mode;if(X.mode=v,!A&&v!==R)if(v==="spread"||v==="sky")Yi.play("spread",v);else Yi.play("fold",v);let{t:z,f:Z}=X;if(gt<0&&!Qe&&!A){let Pt=jt(Math.round(Z),0,s-1);if(it[Pt]>.02)gt=Pt}Ee=gt===X.held?-1:gt,Rt=0;for(let Pt=0;Pt<s;Pt++)if(qt[Pt]=!Qe&&Pt!==gt&&it[Pt]>0?1:0,qt[Pt])Rt++,ht[Pt].set(0,0,0);Be=Qe||A?1:0,yn=-1;let ut=vs[v].rank||((Pt)=>Math.min(Math.abs(Pt-Z),30)),xt=v==="sky"?.012:.006;for(let Pt=0;Pt<s;Pt++)yt[Pt]=A||Qe||Pt===gt?z:z+ce+ut(Pt)*xt;L.fill(0),Et.fill(0),Wt.fill(0),kt.fill(0),sh(),ho.mode(v),X.motion=1/0}let Jr=new so,xo=new bt(9,9),vi=new bt(.3,.5),$r=new B,sr=new B,vo=new Ke;function rh(v){let A=n.getBoundingClientRect();xo.set((v.clientX-A.left)/A.width*2-1,-((v.clientY-A.top)/A.height)*2+1),Jr.setFromCamera(xo,J);let R=-1,z=1/0;for(let Z=0;Z<s;Z++){if(it[Z]<.05||X.held>=0&&Z!==X.held&&tt[Z]<.3)continue;let ut=ah(Z);if(ut>0&&ut<z)R=Z,z=ut}return R}let Kr=new bt;function ah(v){if(vo.copy(ft[v]).invert(),$r.copy(Jr.ray.origin).sub(K[v]).applyQuaternion(vo).divideScalar(it[v]),sr.copy(Jr.ray.direction).applyQuaternion(vo).divideScalar(it[v]),Math.abs(sr.z)<1e-6)return 0;let A=-$r.z/sr.z;return Kr.set(($r.x+A*sr.x)/.5,-($r.y+A*sr.y)/.3155),A>0&&Math.abs(Kr.x)<=1&&Math.abs(Kr.y)<=1?A:0}function Of(v){return Jr.setFromCamera(xo.set(vi.x*2-1,1-vi.y*2),J),it[v]>.05&&ah(v)?Kr:null}let ye=null,yo=!1,oh=()=>X.mode==="wheel"?-.016:X.mode==="sky"?-.02*(s/300)**.5:-.011;n.addEventListener("pointerdown",(v)=>{if(v.button)return;n.setPointerCapture(v.pointerId);let A=et.on;_o(),ye={x:v.clientX,y:v.clientY,x0:v.clientX,y0:v.clientY,t:performance.now(),moved:!1,vx:0,vy:0,quiet:A,hist:[[v.clientX,v.clientY,v.timeStamp]]},n.classList.add("dk-drag")}),n.addEventListener("pointermove",(v)=>{let A=n.getBoundingClientRect();if(vi.set((v.clientX-A.left)/A.width,(v.clientY-A.top)/A.height),yo=v.pointerType==="mouse",!ye){if(v.pointerType==="mouse"){let xt=X.held<0?rh(v):-1;X.hover=xt,n.style.cursor=xt>=0?"pointer":""}return}for(let xt of v.getCoalescedEvents&&v.getCoalescedEvents().length?v.getCoalescedEvents():[v])ye.hist.push([xt.clientX,xt.clientY,xt.timeStamp]);while(ye.hist.length>2&&ye.hist[1][2]<v.timeStamp-150)ye.hist.shift();if(ye.dealt)return;let R=performance.now(),z=Math.max(1,R-ye.t),Z=v.clientX-ye.x,ut=v.clientY-ye.y;if(ye.vx=De(ye.vx,Z/z,.4),ye.vy=De(ye.vy,ut/z,.4),ye.x=v.clientX,ye.y=v.clientY,ye.t=R,Math.hypot(v.clientX-ye.x0,v.clientY-ye.y0)>6)ye.moved=!0;if(!ye.moved)return;if(X.held>=0){let xt=lh(ye.hist);if(!Qe&&xt.up>.9&&xt.dy>40&&xt.up>Math.abs(xt.vx)*.47){ye.dealt=!0,go(xt.vx,xt.vy);return}let Pt=.0105;ie.q.premultiply(mn.setFromEuler(ai.set(ut*Pt,Z*Pt,0))),ie.w.set(ye.vx,ye.vy)}else{let xt=X.mode==="wheel"?-ut:Z;X.ft=jt(X.ft+xt*oh()*(X.mode==="book"?.55:1),0,s-1)}});function Bf(v,A){let R=v.hist.slice(),z=[A.clientX,A.clientY,A.timeStamp],Z=R[R.length-1];if(z[0]!==Z[0]||z[1]!==Z[1])R.push(z);let ut=R[R.length-1];if(R.length<2||z[2]-ut[2]>50||ut===z&&z[2]-Z[2]>50)return{vx:0,vy:0,up:0,dy:0};return lh(R)}function lh(v){let A=v[v.length-1];if(v.length<2)return{vx:0,vy:0,up:0,dy:0};let R=v.length-1;while(R>0&&v[R-1][2]>=A[2]-80)R--;if(R===v.length-1)R--;let z=v[R],Z=Math.max(16,A[2]-z[2]),ut=(A[0]-z[0])/Z,xt=(A[1]-z[1])/Z;return{vx:ut,vy:xt,up:-xt,dy:z[1]-A[1]}}function ch(v){if(!ye)return;n.classList.remove("dk-drag");let A=ye;if(ye=null,A.dealt)return;if(!A.moved){if(A.quiet)return;let z=rh(v);if(X.held>=0)if(z===X.held)Mo();else Qr();else if(z>=0)if(Math.abs(z-X.f)<.5||X.mode==="sky"||X.mode==="book"&&Math.abs(z-(X.f-1))<.5)So(z);else X.ft=z;return}if(X.held>=0){let z=Bf(A,v);if(!Qe&&v.type==="pointerup"&&z.up>.45&&Math.hypot(z.vx,z.vy)>.55&&z.up>Math.abs(z.vx)*.47&&z.dy>20)go(z.vx,z.vy);else ie.w.set(A.vx,A.vy);return}let R=X.mode==="wheel"?-A.vy:A.vx;X.ft=jt(X.ft+R*oh()*260*(X.mode==="book"?.4:1),0,s-1),uh()}n.addEventListener("pointerup",ch),n.addEventListener("pointercancel",ch),n.addEventListener("pointerleave",()=>{X.hover=-1,yo=!1});let hh=0;n.addEventListener("wheel",(v)=>{if(v.preventDefault(),X.held>=0){if(!et.on)ie.q.premultiply(mn.setFromEuler(ai.set(0,(v.deltaX+v.deltaY)*.004,0)));return}let A=Math.abs(v.deltaX)>Math.abs(v.deltaY)?v.deltaX:v.deltaY;X.ft=jt(X.ft+A*(X.mode==="book"?.006:X.mode==="sky"?.03:.01),0,s-1),clearTimeout(hh),hh=setTimeout(uh,140)},{passive:!1});function uh(){if(X.mode!=="sky")X.ft=Math.round(X.ft)}addEventListener("keydown",(v)=>{if(v.metaKey||v.ctrlKey||v.altKey)return;if(v.target.closest&&v.target.closest("input, button, a")){if(v.key!=="Escape")return}if(v.key==="Escape"&&X.held>=0)return Qr();if(X.held>=0){if(et.on){if(v.key===" "||v.key==="Enter")v.preventDefault(),_o();return}if(v.key===" "||v.key==="f")v.preventDefault(),Mo();else if(v.key==="ArrowUp"&&!Qe)v.preventDefault(),go(0,-2.2);return}if(v.key==="ArrowRight"||v.key==="ArrowDown")v.preventDefault(),X.ft=jt(Math.round(X.ft)+1,0,s-1);else if(v.key==="ArrowLeft"||v.key==="ArrowUp")v.preventDefault(),X.ft=jt(Math.round(X.ft)-1,0,s-1);else if(v.key==="Enter")So(jt(Math.round(X.f),0,s-1));else if(v.key>="1"&&v.key<="4")Zr(["book","wheel","spread","sky"][v.key-1])});function Mo(){if(X.held<0)return;ie.ft=ie.ft?0:1,Yi.play("flip")}function So(v){if(X.held=gt=v,Ee=-1,ie.q.identity(),ie.flip=0,ie.ft=0,ie.w.set(0,0),!Qe)ie.w.set(.9,.12);yt[v]=X.t,L[v]=0,Et[v]=0,ho.held(t[v]),Yi.play("take")}function Qr(){_o();let v=X.held;if(X.held=-1,v>=0)yt[v]=X.t,L[v]=0,Et[v]=0,Yi.play("drop");ho.held(null)}function zf(v){if(X.held>=0)Qr();X.ft=v}function kf(){let v=Math.floor(2*jt(Math.round(X.f),0,s-1)/w);for(let A=0;A<D;A++)for(let R of A?[v+A,v-A]:[v])if(R>=0&&R<D&&!W[R])return R;return-1}let bo=new Map;function Gf(v){let A=performance.now()+v;while(performance.now()<A){if(rt.row<0){if(rt.row=kf(),rt.row<0)return!0;rt.k=0,V.setTransform(1,0,0,1,0,0),V.clearRect(0,0,T,C)}let R=rt.row*w+rt.k,z=R>>1;if(z<s){let Z=bo.get(z);if(!Z)Z=a(t[z]),bo.set(z,Z);if(V.setTransform(b/Z.W,0,0,C/Z.H,rt.k*b,0),R&1)Z.back(V,!0),bo.delete(z);else Z.front(V,!0)}if(++rt.k>=w||R+1>=2*s)N.image=P,e.copyTextureToTexture(N,M,null,I.set(0,rt.row*C)),W[rt.row]=1,rt.row=-1}}function dh(){let{clientWidth:v,clientHeight:A}=n;if(!v||!A)return;e.setSize(v,A,!1),J.aspect=v/A,X.aspect=v/A;let R=v<620;if(R!==X.narrow)X.narrow=R,Zr(X.mode,!0);else sh();J.updateProjectionMatrix()}new ResizeObserver(dh).observe(n);let fh=2,Hf=.05,Vf=12,Di=e.extensions.has("EXT_color_buffer_float")||e.extensions.has("EXT_color_buffer_half_float")?new Rn(1,1,{type:qn,samples:4}):null,Eo=new Ze(new us(2,2),new si({uniforms:{tAcc:{value:Di&&Di.texture}},vertexShader:`varying vec2 vUv;
void main() { vUv = uv; gl_Position = vec4(position.xy, 0., 1.); }`,fragmentShader:`uniform sampler2D tAcc;
varying vec2 vUv;
void main() {
vec4 a = texture2D(tAcc, vUv);
if (a.a < 1e-3) discard;
gl_FragColor = vec4(a.rgb / a.a, min(a.a, 1.));
#include <tonemapping_fragment>
#include <colorspace_fragment>
}`,transparent:!0,depthTest:!1,depthWrite:!1}));Eo.frustumCulled=!1,Eo.layers.enableAll();let ph=new ls;ph.add(Eo);let wn={q:new Ke,p:ke(),v:new bt,keep:[],cc:new ae};function Wf(v){let A=gt;if(X.smear=0,!Di||!et.on||A!==X.held||v<=0)return!1;let R=X.t-et.t0;if(R>=et.land)return!1;qr(Math.max(0,R-v),wn.p,wn.q);let z=wn.q.angleTo(ft[A]);if(z<Hf)return!1;let Z=jt(Math.ceil(z/.14),2,Vf),ut=q.find((Zt)=>Zt.visible&&Zt.userData.i===A)||Ot;if(ut.layers.set(fh),e.render(Y,J),e.getDrawingBufferSize(wn.v),Di.width!==wn.v.x||Di.height!==wn.v.y)Di.setSize(wn.v.x,wn.v.y);let xt=e.getClearColor(wn.cc),Pt=e.getClearAlpha();e.setRenderTarget(Di),e.setClearColor(0,0),e.clear(),wn.keep=ut.material.map((Zt)=>[Zt.blending,Zt.blendSrc,Zt.blendDst,Zt.blendAlpha]);for(let Zt of ut.material)Zt.blending=Aa,Zt.blendSrc=Ca,Zt.blendDst=Ra,Zt.blendAlpha=1/Z;J.layers.set(fh);for(let Zt=0;Zt<Z;Zt++){if(qr(Math.max(0,R-v*Zt/Z),wn.p,wn.q),hn.compose(K[A],wn.q,Te.set(it[A],it[A],it[A]*at[A])),ut===Ot)Ot.setMatrixAt(0,hn),Ot.instanceMatrix.needsUpdate=!0;else ut.matrix.copy(hn),ut.matrixWorldNeedsUpdate=!0;e.clearDepth(),e.render(Y,J)}if(ut.material.forEach((Zt,Me)=>{[Zt.blending,Zt.blendSrc,Zt.blendDst,Zt.blendAlpha]=wn.keep[Me]}),hn.compose(K[A],ft[A],Te.set(it[A],it[A],it[A]*at[A])),ut===Ot)Ot.setMatrixAt(0,hn),Ot.instanceMatrix.needsUpdate=!0;else ut.matrix.copy(hn),ut.matrixWorldNeedsUpdate=!0;return ut.layers.set(Nt),e.setRenderTarget(null),e.setClearColor(xt,Pt),e.render(ph,J),J.layers.set(Nt),X.smear=Z,!0}let To=performance.now(),wo=-2,Ao=0,jr=60,Ro=!1,rr=new Float32Array(s),Ji=[],yi=[],Co=[0,1,2,3].map(()=>new B);function mh(v,A){let R=n.clientWidth*A/2,z=n.clientHeight*A/2;for(let ut=0;ut<4;ut++){let xt=Co[ut].set(((ut&1)-.5)*1*Mt[v],((ut>>1)-.5)*.631*Mt[v],0).applyQuaternion(_t[v]).add(st[v]).project(J);if(xt.z>1)return 0;xt.set(xt.x*R,xt.y*z,0)}let Z=(ut,xt)=>Co[ut].distanceTo(Co[xt]);return Math.max(Z(0,1),Z(2,3),Math.max(Z(0,2),Z(1,3))*1/.631)}let Xf=[512,768,1024,1536,2048],gh=(v)=>Xf.find((A)=>A>=v)||2048,Io=(v,A)=>Math.min(v?2048:1600,Math.max(640,Math.round(n.clientWidth*A*(v?.85:.6)/128)*128)),_h=new Set;function Po(v,A,R){let z=i.editionOf(t[v]),Z=z+A;if(!i.prepare(z,A/1e3,R))return!1;return _h.add(Z),!0}let xh=ct.map((v)=>t.findIndex((A)=>i.editionOf(A)===v)).filter((v)=>v>=0);function qf(v,A,R){let z=X.mode==="sky"?512:gh(mh(v,A)),Z=X.held>=0?X.held:v;for(let[ut,xt]of[...xh.map((Pt)=>[Pt,512]),...xh.map((Pt)=>[Pt,z]),[Z,Io(!1,A)],...X.held>=0?[[Z,Io(!0,A)]]:[]])if(!_h.has(i.editionOf(t[ut])+xt)&&!Po(ut,xt,R))return}function vh(v){let A=v-To,R=Math.min(.05,A/1e3);if(To=v,R>.004&&R<.05)jr=De(jr,1/R,.05);X.t+=R,Ao++;let z=Qe?400:70,Z=Math.sqrt(z),ut=Math.ceil(R*Z*2),xt=R/ut;for(let F=0;F<ut;F++)X.fv+=((X.ft-X.f)*z-X.fv*2*Z)*xt,X.f+=X.fv*xt;if(Math.abs(X.ft-X.f)<1e-4&&Math.abs(X.fv)<.001)X.f=X.ft,X.fv=0;let Pt=1-Math.exp(-R*(Qe?30:5.5));if(Be<1){if(yn<0&&!Rt)yn=X.t;if(yn>=0)Be=1-(1-jt((X.t-yn)/.5,0,1))**4}if(ve.p.lerp(ve.pt,Pt),ve.at.lerp(ve.att,Pt),ve.fov=De(ve.fov,ve.fovt,Pt),Y.fog.near=De(Y.fog.near,ve.fogt[0],Pt),Y.fog.far=De(Y.fog.far,ve.fogt[1],Pt),J.position.copy(ve.p),!Qe&&X.held<0)J.position.x+=(vi.x-.5)*.12,J.position.y+=(vi.y-.5)*-.06;let Zt=ve.fov,{x:Me,y:Le}=vi,we=1,Ue=0;if(et.on){let F=X.t-et.t0;If(F),Zt=J.fov,Me=et.lx,Le=.32,we=et.env,Ue=et.hi,ih(F)}else if($n.t>=0){let F=ys(jt((X.t-$n.t)/.7,0,1));if(ih(0),J.position.lerpVectors($n.p,J.position,F),J.lookAt(Te.lerpVectors($n.at,ve.at,F)),Zt=De($n.fov,ve.fov,F),we=De(et.env,1,F),Ue=et.hi*(1-F),F>=1)$n.t=-1}else J.lookAt(ve.at);if(Math.abs(J.fov-Zt)>.01)J.fov=Zt,J.updateProjectionMatrix();if(Y.environmentIntensity=k*we,nt.intensity=1.6*(1+.4*Ue)*(1+(et.on?.5*et.kick:0)),nt.position.copy(J.position).add(Te.set((Me-.5)*3.2,(.5-Le)*2.2+.6+1.6*Ue,-.4-.8*Ue).applyQuaternion(J.quaternion)),X.held>=0&&!ye&&!et.on)if(ie.w.lengthSq()>1e-6){if(ie.q.premultiply(mn.setFromEuler(ai.set(ie.w.y*R*1.8,ie.w.x*R*1.8,0))),ie.w.multiplyScalar(Math.exp(-R*3)),ie.w.lengthSq()<.004)ie.w.set(0,0)}else ie.q.slerp(mn.identity(),1-Math.exp(-R*3.5));if(Jn.set(0,0,0),X.held>=0&&yo&&!ye&&!Qe&&!et.on){let F=2*On()*Math.tan(J.fov*Math.PI/360),Je=it[X.held],Oe=(vi.x*2-1)*F*J.aspect/(1*Je),An=((vi.y*2-1)*F+2*er())/(.631*Je);if(Je>.05)Jn.set(jt(Oe,-1,1)*se[0],jt(An,-1,1)*se[1],0)}ie.lean.lerp(Jn,1-Math.exp(-R*10)),ie.flip=De(ie.flip,ie.ft,1-Math.exp(-R*(Qe?40:9)));let un=vs[X.mode],Ge=Math.max(Math.abs(X.ft-X.f),ve.p.distanceTo(ve.pt),ve.at.distanceTo(ve.att)),Kn=0,dn=Qe?900:140,$i=2*Math.sqrt(dn),hi=1-Math.exp(-R*14),Bn=0;for(let F=0;F<s;F++){if(qt[F]){if(it[F]-=R/ce,it[F]>0)Bn++;else it[F]=0,qt[F]=0,L[F]=0;Ge=1;continue}if(lt[F]=De(lt[F],F===X.hover&&X.held<0?1:0,hi),Ct.th=1,F===X.held)if(et.on)Pf(X.t-et.t0);else rf();else{if(un.at(F),X.held>=0)Ct.sh*=et.on?.1:.28;if(lt[F]>.001){if(X.mode==="wheel")Te.set(0,1,0).applyQuaternion(Ct.q);else{let Je=Jn.set(0,0,1).applyQuaternion(Ct.q);Te.copy(J.position).sub(Ct.p),Te.addScaledVector(Je,-Te.dot(Je))}if(Te.lengthSq()>1e-8)Ct.p.addScaledVector(Te.normalize(),.035*lt[F]);Ct.sh*=1+.12*lt[F]}}if(F===X.held&&et.on){if(R>0)ht[F].copy(Ct.p).sub(K[F]).divideScalar(R);K[F].copy(Ct.p),ft[F].copy(Ct.q),it[F]=Ct.s}else if(Qe)K[F].copy(Ct.p),ht[F].set(0,0,0),ft[F].copy(Ct.q),it[F]=Ct.s;else if(L[F])K[F].copy(Ct.p),ft[F].copy(Ct.q),it[F]=De(it[F],Ct.s,1-Math.exp(-R*12));else if(Ct.s<.01&&F!==X.held)if(ht[F].set(0,0,0),it[F]>.005)it[F]=De(it[F],0,1-Math.exp(-R*18));else it[F]=0,K[F].copy(Ct.p),ft[F].copy(Ct.q),L[F]=1,kt[F]=0,Wt[F]=0;else if(it[F]<=.02&&F!==X.held){if(X.t>=yt[F]&&!Rt)K[F].copy(Ct.p),ft[F].copy(Ct.q),ht[F].set(0,0,0),it[F]=0,L[F]=1,kt[F]=0,Wt[F]=0}else if(X.t>=yt[F]||F===X.held){if(Et[F]&&F!==X.held)K[F].add(Te.copy(Ct.p).sub(st[F])),ft[F].premultiply(mn.copy(_t[F]).invert().premultiply(Ct.q));let Je=0;if(F!==X.held&&F!==Ee){In(X.mode,Ct.q,Jn),Te.copy(K[F]).sub(Ct.p);let Oe=Te.addScaledVector(Jn,-Te.dot(Jn)).length(),An=X.mode==="wheel";Je=ze(X.mode,Ct.s)*jt(Math.max(An?(Oe-.002)/.006:Oe/.06,ft[F].angleTo(Ct.q)/(An?.03:.12)),0,1)}if(Te.copy(Ct.p).addScaledVector(Jn,Je).sub(K[F]),ht[F].addScaledVector(Te,dn*R).multiplyScalar(Math.exp(-$i*R)),K[F].addScaledVector(ht[F],R),ft[F].slerp(Ct.q,1-Math.exp(-R*11)),it[F]=kt[F]?De(it[F],0,1-Math.exp(-R*20)):De(it[F],Ct.s,1-Math.exp(-R*10)),F!==X.held&&K[F].distanceToSquared(Ct.p)<4e-6&&ht[F].lengthSq()<1e-4&&ft[F].angleTo(Ct.q)<.01)L[F]=1,kt[F]=0,Wt[F]=0,K[F].copy(Ct.p),ft[F].copy(Ct.q),ht[F].set(0,0,0)}if(st[F].copy(Ct.p),_t[F].copy(Ct.q),Mt[F]=Ct.s,Et[F]=F===X.held?0:1,tt[F]=De(tt[F],Ct.sh,1-Math.exp(-R*8)),at[F]=Qe||L[F]?Ct.th:De(at[F],Ct.th,1-Math.exp(-R*10)),it[F]>.05||Ct.s>.05)Ge=Math.max(Ge,X.t<yt[F]?1:Math.max(K[F].distanceTo(Ct.p),Math.abs(it[F]-Ct.s))/Math.max(Ct.s,.1));if(F===X.held)Kn=Math.max(K[F].distanceTo(Ct.p),ft[F].angleTo(Ct.q))}if(Rt=Bn,Ge=Math.max(Ge,1-Be),gt>=0&&gt!==X.held&&(gt===Ee?L[gt]:Ht(gt)))gt=Ee=-1;if(!Qe)li();for(let F=0;F<s;F++){if(Qe||L[F]||kt[F]||F===X.held||X.t<yt[F]||it[F]<=.03){Wt[F]=0,It[F]=1/0;continue}let Je=K[F].distanceTo(st[F]);if(Je<It[F]-.002)It[F]=Je,Wt[F]=0;else Wt[F]+=R;if(Wt[F]>.8)kt[F]=1}for(let F=0;F<s;F++){if(hn.compose(K[F],ft[F],Te.set(it[F],it[F],it[F]*at[F])),F===gt){Ot.setMatrixAt(0,hn),Vt.attributes.aCell.setXYZW(0,Bt.getX(F),Bt.getY(F),Bt.getZ(F),Bt.getW(F)),Vt.attributes.aShade.setX(0,tt[F]),Vt.attributes.aEd.setX(0,$t.getX(F));for(let Je of[Ot.instanceMatrix,Vt.attributes.aCell,Vt.attributes.aShade,Vt.attributes.aEd])Je.needsUpdate=!0;hn.makeScale(0,0,0)}if(X.solo&&F!==X.held)hn.makeScale(0,0,0);St.setMatrixAt(F,hn),Yt.setX(F,tt[F]),rr[F]=it[F]/Math.max(.05,K[F].distanceTo(J.position))}if(Ji.length=0,yi.length=0,gt>=0)Ji.push(gt);let ui=X.mode==="sky"||gt>=0?-1:jt(Math.round(X.f),0,s-1),Xe=X.mode==="book"&&ui>0?ui-1:-1;for(let F of[ui,Xe])if(F>=0&&F!==gt&&it[F]>=.2)Ji.push(F);for(let F=0;F<s;F++){if(F===gt||F===ui||F===Xe||it[F]<.2||tt[F]<.5)continue;if(yi.length<x||rr[F]>rr[yi[yi.length-1]]){if(yi.push(F),yi.sort((Je,Oe)=>rr[Oe]-rr[Je]),yi.length>x)yi.pop()}}for(let F of yi)if(Ji.length<x)Ji.push(F);for(let F of q)if(!Ji.includes(F.userData.i))F.visible=!1,F.userData.i=-1;let Ln=e.getPixelRatio(),Qn=performance.now()+(Ao<4?60:jt(A*(Ge<.01?.5:.25),3,60)),zn=Math.abs(X.fv)>8,kn=!1;Ot.visible=gt>=0;for(let F of Ji){let Je=F===X.held?Io(et.on,Ln):(F===ui||F===Xe)&&!zn?gh(mh(F,Ln)):512,Oe=Qt.get(F);if(!kn&&(!Oe||Oe.w<Je)){let Ms=Po(F,Je,Oe?Qn:0)?Je:!Oe&&Po(F,512,Qn)?512:0;if(Ms)$e(F,Ms),kn=!0}let An=Qt.get(F);if(!An)continue;let Gn=q.find((Ms)=>Ms.userData.i===F)||q.find((Ms)=>Ms.userData.i<0);if(!Gn)continue;if(Gn.material[0].map!==An.tex[0])Gn.material[0].map=An.tex[0],Gn.material[1].map=An.tex[1];Gn.userData.i=F,Gn.matrix.compose(K[F],ft[F],Te.set(it[F],it[F],it[F]*at[F])),Gn.matrixWorldNeedsUpdate=!0,Gn.material[2].color.setHex(mt[ct.indexOf(An.a.edition)]);let yh=Math.min(1,tt[F]);if(Gn.material[0].color.setScalar(yh),Gn.material[1].color.setScalar(yh),Gn.visible=!X.solo||F===X.held,Gn.layers.set(F===gt?Nt:0),F===gt)Ot.visible=!1;St.setMatrixAt(F,hn.makeScale(0,0,0))}if(et.on&&X.t-et.t0<et.end||$n.t>=0)Ge=Math.max(Ge,1);if(X.motion=Ge,X.hand=Kn,St.instanceMatrix.needsUpdate=!0,Yt.needsUpdate=!0,J.layers.set(0),e.render(Y,J),gt>=0){if(J.layers.set(Nt),e.autoClear=!1,e.clearDepth(),!Wf(R))e.render(Y,J);e.autoClear=!0}if(Gf(kn?2:Ao<3?12:6)&&!kn&&Ge<.01)qf(X.held>=0?X.held:jt(Math.round(X.f),0,s-1),Ln,Qn);ne(v,R,kn);let jn=X.held>=0?X.held:jt(Math.round(X.f),0,s-1);if(jn!==wo){let F=wo;if(wo=jn,ho.at(t[jn]),F>=0&&X.held<0&&!Ro)Yi.play("page",X.mode);Ro=!1}requestAnimationFrame(vh)}Zr("book",!0),dh(),ve.p.copy(ve.pt),ve.at.copy(ve.att),ve.fov=ve.fovt,[Y.fog.near,Y.fog.far]=ve.fogt;for(let v=0;v<s;v++)K[v].set(ri[v][0]*.02,-1.4-Math.min(v,200)*.002,.6),yt[v]=Qe?0:.25+Math.min(v,40)*.012;return requestAnimationFrame((v)=>{To=v,vh(v)}),{setMode:Zr,find:zf,take:So,drop:Qr,flip:Mo,sound:Yi,jumpQuiet:(v)=>{Ro=!0,X.ft=v,X.f=v},cards:t,state:X,filled:()=>W.every(Boolean),big:Qt,pool:q,P:K,Q:ft,S:it,TH:at,T:.011,pin:L,CW:1,CH:.631,lifted:()=>gt,camera:J}}function iv(t){if(window.__deck=t,fo.addEventListener("click",(s)=>{let r=s.target.closest("button");if(!r)return;if(t.setMode(r.dataset.m),s.detail)r.blur()}),addEventListener("resize",uo),uo(),document.fonts)document.fonts.ready.then(uo);sf.addEventListener("click",(s)=>{let r=s.target.closest("button");if(!r)return;if(r.dataset.a==="turn")t.flip();else t.drop()});let e=Zi(".dk-find input"),n=(s)=>{if(s=s.trim().toLowerCase(),!s)return-1;let r=s.replace(/^no\.?\s*/,""),a=/^\d+$/.test(r)?t.cards.findIndex((o)=>o.no===Number(r)):-1;if(a<0)a=t.cards.findIndex((o)=>o.name.toLowerCase().startsWith(s)||o.id.toLowerCase().startsWith(s)||(o.github||o.x||"").toLowerCase().startsWith(s));if(a<0)a=t.cards.findIndex((o)=>o.name.toLowerCase().includes(s));return a};e.addEventListener("input",()=>{let s=n(e.value);if(s>=0)t.find(s)}),e.addEventListener("keydown",(s)=>{if(s.key==="Enter"){let r=n(e.value);if(r>=0)t.find(r),t.take(r);e.blur()}if(s.key==="Escape")e.blur()});let i=()=>{let s=decodeURIComponent(location.hash.slice(1)).toLowerCase();if(!s)return;let r=t.cards.findIndex((a)=>a.id.toLowerCase()===s);if(r>=0)t.jumpQuiet(r)};i(),addEventListener("hashchange",i)}ev().catch((t)=>{Yc(),console.error(t)});
