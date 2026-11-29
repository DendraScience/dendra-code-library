def pressure_mb(v):
    """Barometric pressure in millibars (hPa). The GOES transmitter only
    carries a small number, so the logger compresses the reading; this
    undoes it.

    >>> round(pressure_mb(59), 2)
    1003.0
    """
    return (v / 0.59) + 903
