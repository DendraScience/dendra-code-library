def well_level(pressure, psi2meter, wellhead_height, cable_length, calibration=None):
    """Depth of ground water below the surface, in negative meters, from a
    pressure transducer reading in psi. The calibration is optional."""
    level = psi2meter * pressure + wellhead_height - cable_length
    if calibration is not None:
        level += calibration
    return level
