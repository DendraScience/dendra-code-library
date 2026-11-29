def corrected_air_temp(temp_c, offset):
    """Air temperature (degC) corrected by the sensor's calibration offset.

    Readings below -40 are outside the sensor's range. Above 60 the sensor
    has failed.

    >>> corrected_air_temp(10.0, 0.5)
    10.5
    >>> corrected_air_temp(-45.0, 0.5) is None
    True
    """
    if temp_c > 60:
        raise ValueError("sensor fault: above 60 C")
    if temp_c < -40:
        return None
    return temp_c + offset
