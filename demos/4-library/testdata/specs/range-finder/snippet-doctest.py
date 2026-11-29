def water_level(distance, height):
    """Water or snow level (m) from a sonic range finder mounted `height`
    meters above the ground. The sensor measures the distance (m) down to
    the surface.

    >>> water_level(1.25, 3.5)
    2.25
    """
    return height - distance
