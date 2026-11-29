def well_level(pressure, psi2meter, wellhead_height, cable_length, calibration=None):
    """Depth of ground water below the surface, in negative meters, from a
    pressure transducer reading in psi. The calibration is optional.

    >>> round(well_level(10, 0.703, 1.2, 15.0), 3)
    -6.77
    >>> round(well_level(10, 0.703, 1.2, 15.0, 0.05), 3)
    -6.72
    """
    level = psi2meter * pressure + wellhead_height - cable_length
    if calibration is not None:
        level += calibration
    return level
