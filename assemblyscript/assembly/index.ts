// The entry file of your WebAssembly module.

import {
  getAttributeDouble,
  getInputDouble,
  setOutputDouble,
  setOutputNull,
} from "./env";

export function add(): void {
  const a = getInputDouble(0);
  const b = getInputDouble(1);
  const c = getAttributeDouble("c");
  setOutputDouble(0, a + b + c);
}

export function goesBarometricPressureConversion(): void {
  const v = getInputDouble(0);
  setOutputDouble(0, v * 0.59 + 903);
}

export function relativeHumidityEnforceMaximum(): void {
  const v = getInputDouble(0);
  if (v > 108) {
    setOutputNull(0);
  } else if (v > 100 && v <= 108) {
    setOutputDouble(0, 100);
  } else {
    setOutputDouble(0, v);
  }
}

export function dischargeUsingRatingsCurve(): void {
  const v = getInputDouble(0);
  const cr = getAttributeDouble("Cr");
  const zeroFlow = getAttributeDouble("zero_flow");
  const exponent = getAttributeDouble("exponent");
  setOutputDouble(0, cr * (v - zeroFlow) ** exponent);
}

export function dischargeUsingDualRatingsCurve(): void {
  const v = getInputDouble(0);
  const streamThreshold = getAttributeDouble("stream_threshold");
  const crH = getAttributeDouble("CrH");
  const crL = getAttributeDouble("CrL");
  const zeroFlow = getAttributeDouble("zero_flow");
  const exponentH = getAttributeDouble("exponentH");
  const exponentL = getAttributeDouble("exponentL");
  if (v > streamThreshold) {
    setOutputDouble(0, crH * (v - zeroFlow) ** exponentH);
  } else {
    setOutputDouble(0, crL * (v - zeroFlow) ** exponentL);
  }
}
